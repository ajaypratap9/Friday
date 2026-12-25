// Package store manages SQLite persistence, schema migrations, WAL monitoring, and backups.
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite" // Pure-Go SQLite driver with FTS5 and WAL support.

	"github.com/ajay/friday/internal/clock"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

const (
	// DefaultDBBudgetBytes is the pilot SQLite main file target (96 MiB) per reference/vps.md.
	DefaultDBBudgetBytes int64 = 96 * 1024 * 1024
	// DefaultWALAlertBytes is the WAL growth alert threshold (16 MiB) per reference/vps.md.
	DefaultWALAlertBytes int64 = 16 * 1024 * 1024
)

// BudgetPolicy defines thresholds for storage pressure and WAL growth alerting.
type BudgetPolicy struct {
	DBBudgetBytes int64
	WALAlertBytes int64
}

// DefaultBudgetPolicy returns the pilot sizing thresholds from reference/vps.md.
func DefaultBudgetPolicy() BudgetPolicy {
	return BudgetPolicy{
		DBBudgetBytes: DefaultDBBudgetBytes,
		WALAlertBytes: DefaultWALAlertBytes,
	}
}

// StorageMetrics captures SQLite disk, WAL, and queue health indicators.
type StorageMetrics struct {
	PageCount            int64 `json:"page_count"`
	FreelistCount        int64 `json:"freelist_count"`
	PageSizeBytes        int64 `json:"page_size_bytes"`
	MainDBBytes          int64 `json:"main_db_bytes"`
	WALBytes             int64 `json:"wal_bytes"`
	TotalBytes           int64 `json:"total_bytes"`
	OldestEventSeq       int64 `json:"oldest_event_seq"`
	LatestEventSeq       int64 `json:"latest_event_seq"`
	OldestQueuedStepMS   int64 `json:"oldest_queued_step_ms"`
	TimedOutLeases       int64 `json:"timed_out_leases"`
	TaskCount            int64 `json:"task_count"`
	Warn70               bool  `json:"warn_70"`
	RejectNonessential85 bool  `json:"reject_nonessential_85"`
	ReserveOnly95        bool  `json:"reserve_only_95"`
	WALAlert             bool  `json:"wal_alert"`
}

// CheckpointResult reports the outcome of a SQLite WAL checkpoint.
type CheckpointResult struct {
	Busy               int `json:"busy"`
	LogFrames          int `json:"log_frames"`
	CheckpointedFrames int `json:"checkpointed_frames"`
}

// RestoreReport summarizes an isolated backup verification run.
type RestoreReport struct {
	IntegrityCheckOK   bool  `json:"integrity_check_ok"`
	ForeignKeyCheckOK  bool  `json:"foreign_key_check_ok"`
	TasksRestored      int64 `json:"tasks_restored"`
	StepsRestored      int64 `json:"steps_restored"`
	LeasesInvalidated  int64 `json:"leases_invalidated"`
	GrantsRevoked      int64 `json:"grants_revoked"`
	OutboxCancelled    int64 `json:"outbox_cancelled"`
	TombstonesPurged   int64 `json:"tombstones_purged"`
	SchedulesDisabled  int64 `json:"schedules_disabled"`
	GraphsDisabled     int64 `json:"graphs_disabled"`
	CallsExpired       int64 `json:"calls_expired"`
}

// Store serializes SQLite writes on a single connection while allowing bounded concurrent reads.
type Store struct {
	path   string
	writer *sql.DB
	reader *sql.DB
	clock  clock.Clock
	policy BudgetPolicy
}

// Open opens or creates a SQLite database at dbPath with WAL, foreign_keys, and busy_timeout enabled.
func Open(ctx context.Context, dbPath string, clk clock.Clock, policy BudgetPolicy) (*Store, error) {
	if dbPath == "" || dbPath == ":memory:" {
		return nil, errors.New("store requires a filesystem path for WAL and backup operations")
	}
	if clk == nil {
		clk = clock.RealClock{}
	}
	if policy.DBBudgetBytes <= 0 {
		policy.DBBudgetBytes = DefaultDBBudgetBytes
	}
	if policy.WALAlertBytes <= 0 {
		policy.WALAlertBytes = DefaultWALAlertBytes
	}

	if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
		return nil, fmt.Errorf("create db directory: %w", err)
	}

	dsn := buildDSN(dbPath)
	writer, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite writer: %w", err)
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)

	if err := configurePragmas(ctx, writer); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("configure writer pragmas: %w", err)
	}

	reader, err := sql.Open("sqlite", dsn)
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("open sqlite reader: %w", err)
	}
	reader.SetMaxOpenConns(2)
	reader.SetMaxIdleConns(2)

	if err := configurePragmas(ctx, reader); err != nil {
		_ = reader.Close()
		_ = writer.Close()
		return nil, fmt.Errorf("configure reader pragmas: %w", err)
	}

	return &Store{
		path:   dbPath,
		writer: writer,
		reader: reader,
		clock:  clk,
		policy: policy,
	}, nil
}

func buildDSN(dbPath string) string {
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	return "file:" + dbPath + "?" + q.Encode()
}

func configurePragmas(ctx context.Context, db *sql.DB) error {
	for _, stmt := range []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA journal_mode = WAL;",
		"PRAGMA synchronous = NORMAL;",
		"PRAGMA busy_timeout = 5000;",
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

// Close shuts down the read and write database pools cleanly.
func (s *Store) Close() error {
	errR := s.reader.Close()
	errW := s.writer.Close()
	return errors.Join(errR, errW)
}

// Path returns the filesystem path of the SQLite main file.
func (s *Store) Path() string {
	return s.path
}

// Writer exposes the single-writer SQL handle for package-internal transactions.
func (s *Store) Writer() *sql.DB {
	return s.writer
}

// Reader exposes the bounded read-only SQL handle.
func (s *Store) Reader() *sql.DB {
	return s.reader
}

// Clock returns the configured injectable clock.
func (s *Store) Clock() clock.Clock {
	return s.clock
}

// Migrate applies embedded SQL migrations idempotently under a schema_migrations ledger.
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.writer.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			checksum TEXT NOT NULL,
			applied_utc INTEGER NOT NULL
		);
	`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		return fmt.Errorf("read embedded migrations: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		name := entry.Name()
		raw, err := fs.ReadFile(migrationFiles, "migrations/"+name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		sum := sha256.Sum256(raw)
		checksum := hex.EncodeToString(sum[:])

		var existingChecksum string
		err = s.writer.QueryRowContext(
			ctx,
			`SELECT checksum FROM schema_migrations WHERE version = ?`,
			name,
		).Scan(&existingChecksum)
		if err == nil {
			if existingChecksum != checksum {
				return fmt.Errorf("migration %s checksum mismatch: recorded %s != embedded %s", name, existingChecksum, checksum)
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check migration %s: %w", name, err)
		}

		tx, err := s.writer.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, string(raw)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("execute migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO schema_migrations(version, checksum, applied_utc) VALUES (?, ?, ?)`,
			name,
			checksum,
			s.clock.NowUnixMS(),
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
	}
	return nil
}

// MigrationCount returns the number of applied schema migrations.
func (s *Store) MigrationCount(ctx context.Context) (int, error) {
	var count int
	err := s.reader.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&count)
	return count, err
}

// ExpectedMigrationCount returns the number of embedded SQL migration files.
func ExpectedMigrationCount() int {
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			count++
		}
	}
	return count
}

// EnsureOwner ensures an owner row exists in owners (used in tests and explicit owner setup).
func (s *Store) EnsureOwner(ctx context.Context, owner, displayName string) error {
	now := s.clock.NowUnixMS()
	_, err := s.writer.ExecContext(
		ctx,
		`INSERT OR IGNORE INTO owners(owner, display_name, bootstrap_completed, recovery_configured, created_utc, updated_utc, version)
		 VALUES (?, ?, 1, 0, ?, ?, 1)`,
		owner,
		displayName,
		now,
		now,
	)
	return err
}

// IntegrityCheck verifies SQLite B-tree integrity and foreign key constraints.
func (s *Store) IntegrityCheck(ctx context.Context) error {
	var integrity string
	if err := s.reader.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return fmt.Errorf("integrity_check failed: %w", err)
	}
	if integrity != "ok" {
		return fmt.Errorf("integrity_check returned %q", integrity)
	}

	rows, err := s.reader.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("foreign_key_check failed: %w", err)
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("foreign_key_check detected constraint violation")
	}
	return rows.Err()
}

// Metrics reads current SQLite storage, WAL size, and queue depth metrics.
func (s *Store) Metrics(ctx context.Context) (StorageMetrics, error) {
	var m StorageMetrics
	if err := s.reader.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&m.PageCount); err != nil {
		return m, fmt.Errorf("page_count: %w", err)
	}
	if err := s.reader.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&m.FreelistCount); err != nil {
		return m, fmt.Errorf("freelist_count: %w", err)
	}
	if err := s.reader.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&m.PageSizeBytes); err != nil {
		return m, fmt.Errorf("page_size: %w", err)
	}

	if fi, err := os.Stat(s.path); err == nil {
		m.MainDBBytes = fi.Size()
	} else {
		m.MainDBBytes = m.PageCount * m.PageSizeBytes
	}
	if fi, err := os.Stat(s.path + "-wal"); err == nil {
		m.WALBytes = fi.Size()
	}
	m.TotalBytes = m.MainDBBytes + m.WALBytes

	_ = s.reader.QueryRowContext(ctx, `SELECT COALESCE(MIN(seq), 0), COALESCE(MAX(seq), 0) FROM events`).
		Scan(&m.OldestEventSeq, &m.LatestEventSeq)
	_ = s.reader.QueryRowContext(ctx, `SELECT COALESCE(MIN(due_utc), 0) FROM steps WHERE step_state = 'queued'`).
		Scan(&m.OldestQueuedStepMS)
	_ = s.reader.QueryRowContext(
		ctx,
		`SELECT count(*) FROM steps WHERE step_state = 'running' AND lease_until IS NOT NULL AND lease_until <= ?`,
		s.clock.NowUnixMS(),
	).Scan(&m.TimedOutLeases)
	_ = s.reader.QueryRowContext(ctx, `SELECT count(*) FROM tasks`).Scan(&m.TaskCount)

	ratioPct := (m.TotalBytes * 100) / s.policy.DBBudgetBytes
	m.Warn70 = ratioPct >= 70
	m.RejectNonessential85 = ratioPct >= 85
	m.ReserveOnly95 = ratioPct >= 95
	m.WALAlert = m.WALBytes >= s.policy.WALAlertBytes
	return m, nil
}

// CheckpointWAL checkpoints the WAL using the requested mode ("PASSIVE", "RESTART", "TRUNCATE").
func (s *Store) CheckpointWAL(ctx context.Context, mode string) (CheckpointResult, error) {
	switch mode {
	case "PASSIVE", "FULL", "RESTART", "TRUNCATE":
	default:
		return CheckpointResult{}, fmt.Errorf("unsupported checkpoint mode %q", mode)
	}
	var res CheckpointResult
	err := s.writer.QueryRowContext(ctx, fmt.Sprintf("PRAGMA wal_checkpoint(%s)", mode)).
		Scan(&res.Busy, &res.LogFrames, &res.CheckpointedFrames)
	if err != nil {
		return res, fmt.Errorf("wal_checkpoint(%s): %w", mode, err)
	}
	return res, nil
}

// ExpireEphemeral deletes expired transient deliveries and pairings while retaining unresolved work.
func (s *Store) ExpireEphemeral(ctx context.Context, nowMS int64) (int64, error) {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	var total int64

	res, err := tx.ExecContext(
		ctx,
		`DELETE FROM outbox_deliveries WHERE state IN ('delivered','expired','cancelled') AND expires_utc <= ?`,
		nowMS,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	n, _ := res.RowsAffected()
	total += n

	res, err = tx.ExecContext(
		ctx,
		`DELETE FROM pairings WHERE state IN ('approved','rejected','expired') AND expires_utc <= ?`,
		nowMS,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	n, _ = res.RowsAffected()
	total += n

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return total, nil
}

// BackupTo creates a consistent online SQLite snapshot at destPath using VACUUM INTO.
func (s *Store) BackupTo(ctx context.Context, destPath string) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o750); err != nil {
		return fmt.Errorf("create backup dir: %w", err)
	}
	_ = os.Remove(destPath)
	if _, err := s.writer.ExecContext(ctx, `VACUUM INTO ?`, destPath); err != nil {
		return fmt.Errorf("vacuum into backup: %w", err)
	}
	return nil
}

// RestoreAndVerify copies backupPath into an isolated targetPath, runs integrity checks,
// and neutralizes active worker leases, pending pushes, and unconsumed grants so stale
// external actions cannot replay after restoration (R22).
func RestoreAndVerify(ctx context.Context, backupPath, targetPath string, clk clock.Clock) (RestoreReport, error) {
	var rep RestoreReport
	raw, err := os.ReadFile(backupPath)
	if err != nil {
		return rep, fmt.Errorf("read backup: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o750); err != nil {
		return rep, fmt.Errorf("create restore dir: %w", err)
	}
	if err := os.WriteFile(targetPath, raw, 0o600); err != nil {
		return rep, fmt.Errorf("write restored db: %w", err)
	}

	restored, err := Open(ctx, targetPath, clk, DefaultBudgetPolicy())
	if err != nil {
		return rep, err
	}
	defer func() { _ = restored.Close() }()

	if err := restored.IntegrityCheck(ctx); err != nil {
		return rep, err
	}
	rep.IntegrityCheckOK = true
	rep.ForeignKeyCheckOK = true

	now := restored.clock.NowUnixMS()
	tx, err := restored.writer.BeginTx(ctx, nil)
	if err != nil {
		return rep, err
	}

	// Fence active in-flight leases by incrementing generation and clearing lease_until.
	r1, err := tx.ExecContext(
		ctx,
		`UPDATE steps
		 SET generation = generation + 1, lease_until = NULL, step_state = 'uncertain', updated_utc = ?
		 WHERE step_state = 'running' AND receipt IS NULL`,
		now,
	)
	if err != nil {
		_ = tx.Rollback()
		return rep, err
	}
	rep.LeasesInvalidated, _ = r1.RowsAffected()

	// Cancel pending outbox pushes so recovery does not replay stale notifications.
	r2, err := tx.ExecContext(
		ctx,
		`UPDATE outbox_deliveries SET state = 'cancelled' WHERE state = 'pending'`,
	)
	if err != nil {
		_ = tx.Rollback()
		return rep, err
	}
	rep.OutboxCancelled, _ = r2.RowsAffected()

	// Revoke unused grants during isolated restore.
	r3, err := tx.ExecContext(
		ctx,
		`UPDATE grants SET revoked_utc = ? WHERE used = 0 AND revoked_utc IS NULL`,
		now,
	)
	if err != nil {
		_ = tx.Rollback()
		return rep, err
	}
	rep.GrantsRevoked, _ = r3.RowsAffected()

	// Propagate deletion tombstones to FTS snippets, embeddings, and active memory rows on restore.
	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM memory_fts WHERE EXISTS (
			SELECT 1 FROM memory_tombstones t
			WHERE t.owner = memory_fts.owner AND t.memory_id = memory_fts.memory_id
		) OR EXISTS (
			SELECT 1 FROM memory_versions m
			WHERE m.owner = memory_fts.owner AND m.memory_id = memory_fts.memory_id AND m.tombstoned_utc IS NOT NULL
		)`,
	); err != nil {
		_ = tx.Rollback()
		return rep, err
	}
	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM memory_embeddings WHERE EXISTS (
			SELECT 1 FROM memory_tombstones t
			WHERE t.owner = memory_embeddings.owner AND t.memory_id = memory_embeddings.memory_id
		)`,
	); err != nil {
		_ = tx.Rollback()
		return rep, err
	}
	r4, err := tx.ExecContext(
		ctx,
		`DELETE FROM memory_versions WHERE tombstoned_utc IS NOT NULL OR EXISTS (
			SELECT 1 FROM memory_tombstones t
			WHERE t.owner = memory_versions.owner AND t.memory_id = memory_versions.memory_id
		)`,
	)
	if err != nil {
		_ = tx.Rollback()
		return rep, err
	}
	rep.TombstonesPurged, _ = r4.RowsAffected()

	// Disable scheduled/reviewed learned recipes cleanly so restore never auto-runs stale routines (R22).
	if hasTableInTx(ctx, tx, "learned_recipes") {
		r5, err := tx.ExecContext(
			ctx,
			`UPDATE learned_recipes SET status = 'disabled', approved_grant_digest = '', updated_utc = ?
			 WHERE status IN ('scheduled', 'reviewed')`,
			now,
		)
		if err != nil {
			_ = tx.Rollback()
			return rep, err
		}
		rep.SchedulesDisabled, _ = r5.RowsAffected()
	}

	// Freeze active/planned specialist orchestration graphs until owner reconciles after restore.
	if hasTableInTx(ctx, tx, "work_graphs") {
		r6, err := tx.ExecContext(
			ctx,
			`UPDATE work_graphs SET status = 'disabled', orchestration_disabled = 1, active_heavy_workers = 0, updated_utc = ?
			 WHERE status IN ('planned', 'running', 'paused_budget')`,
			now,
		)
		if err != nil {
			_ = tx.Rollback()
			return rep, err
		}
		rep.GraphsDisabled, _ = r6.RowsAffected()
	}

	// Expire any stale in-flight incoming call invitations so restore does not phantom-ring.
	r7, err := tx.ExecContext(
		ctx,
		`UPDATE calls SET state = 'expired' WHERE state IN ('offered', 'claimed')`,
	)
	if err != nil {
		_ = tx.Rollback()
		return rep, err
	}
	rep.CallsExpired, _ = r7.RowsAffected()

	if err := tx.Commit(); err != nil {
		return rep, err
	}

	_ = restored.reader.QueryRowContext(ctx, `SELECT count(*) FROM tasks`).Scan(&rep.TasksRestored)
	_ = restored.reader.QueryRowContext(ctx, `SELECT count(*) FROM steps`).Scan(&rep.StepsRestored)
	return rep, nil
}

func hasTableInTx(ctx context.Context, tx *sql.Tx, name string) bool {
	var c int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&c); err != nil {
		return false
	}
	return c > 0
}
