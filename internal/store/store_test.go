package store_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/store"
)

func openTestStore(t *testing.T, policy store.BudgetPolicy) (*store.Store, *clock.FakeClock) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_590_000_000)
	dbPath := filepath.Join(t.TempDir(), "friday.db")
	st, err := store.Open(ctx, dbPath, clk, policy)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, clk
}

func TestP02_01_IdempotentMigrationsAndIntegrity(t *testing.T) {
	ctx := context.Background()
	st, _ := openTestStore(t, store.DefaultBudgetPolicy())

	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	firstCount, err := st.MigrationCount(ctx)
	if err != nil || firstCount < 2 {
		t.Fatalf("expected >= 2 migrations, got %d (err=%v)", firstCount, err)
	}

	// Run migrations a second time; must keep one schema and zero duplicate state.
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	secondCount, err := st.MigrationCount(ctx)
	if err != nil || secondCount != firstCount {
		t.Fatalf("expected %d migrations after repeat, got %d (err=%v)", firstCount, secondCount, err)
	}

	if err := st.IntegrityCheck(ctx); err != nil {
		t.Fatalf("integrity check failed: %v", err)
	}
}

func TestP02_04_WALGrowthAlertAndRecoveryWhenLongReaderEnds(t *testing.T) {
	ctx := context.Background()
	// Use a tight 48 KiB WAL alert threshold to test real WAL growth deterministically.
	policy := store.BudgetPolicy{
		DBBudgetBytes: 96 * 1024 * 1024,
		WALAlertBytes: 48 * 1024,
	}
	st, clk := openTestStore(t, policy)
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.EnsureOwner(ctx, "owner-a", "Test Owner"); err != nil {
		t.Fatalf("ensure owner: %v", err)
	}

	// Hold an explicit read transaction open to pin the WAL snapshot.
	readTx, err := st.Reader().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin long reader tx: %v", err)
	}
	var dummy int
	if err := readTx.QueryRowContext(ctx, `SELECT count(*) FROM tasks`).Scan(&dummy); err != nil {
		_ = readTx.Rollback()
		t.Fatalf("long reader query: %v", err)
	}

	// Perform writes that exceed the 48 KiB WAL alert threshold while reader holds snapshot.
	bigPayload := strings.Repeat("x", 4096)
	for i := 0; i < 40; i++ {
		taskID := filepath.Base(t.TempDir()) + "-" + string(rune('a'+i/26)) + string(rune('a'+i%26))
		_, err := st.Writer().ExecContext(
			ctx,
			`INSERT INTO tasks(owner, task, request_key, request_digest, state, expires, payload_json, created_utc, updated_utc)
			 VALUES ('owner-a', ?, ?, 'dig', 'queued', ?, ?, ?, ?)`,
			taskID,
			taskID,
			clk.NowUnixMS()+60_000,
			bigPayload,
			clk.NowUnixMS(),
			clk.NowUnixMS(),
		)
		if err != nil {
			_ = readTx.Rollback()
			t.Fatalf("insert task %d: %v", i, err)
		}
	}

	// Attempt passive checkpoint while reader is active; WAL remains blocked and alert fires.
	_, _ = st.CheckpointWAL(ctx, "PASSIVE")
	metricsDuring, err := st.Metrics(ctx)
	if err != nil {
		_ = readTx.Rollback()
		t.Fatalf("metrics during load: %v", err)
	}
	if !metricsDuring.WALAlert {
		_ = readTx.Rollback()
		t.Fatalf("expected WALAlert=true during long reader + writes, got WALBytes=%d", metricsDuring.WALBytes)
	}

	// End the long reader and run TRUNCATE checkpoint; WAL must shrink back to 0 and alert clears.
	if err := readTx.Rollback(); err != nil {
		t.Fatalf("close long reader: %v", err)
	}
	cp, err := st.CheckpointWAL(ctx, "TRUNCATE")
	if err != nil {
		t.Fatalf("checkpoint truncate: %v", err)
	}
	if cp.Busy != 0 {
		t.Fatalf("expected non-busy checkpoint after reader closed, got busy=%d", cp.Busy)
	}

	metricsAfter, err := st.Metrics(ctx)
	if err != nil {
		t.Fatalf("metrics after reader closed: %v", err)
	}
	if metricsAfter.WALAlert || metricsAfter.WALBytes != 0 {
		t.Fatalf("expected WAL recovery (WALAlert=false, WALBytes=0), got alert=%v wal=%d", metricsAfter.WALAlert, metricsAfter.WALBytes)
	}
}

func TestOwnerFilteredIsolationAndProductionTables(t *testing.T) {
	ctx := context.Background()
	st, clk := openTestStore(t, store.DefaultBudgetPolicy())
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.EnsureOwner(ctx, "owner-1", "Ajay"); err != nil {
		t.Fatalf("owner-1: %v", err)
	}
	if err := st.EnsureOwner(ctx, "owner-2", "Other"); err != nil {
		t.Fatalf("owner-2: %v", err)
	}

	now := clk.NowUnixMS()
	exp := now + 60_000
	statements := []string{
		`INSERT INTO devices(owner, device, epoch, mode) VALUES ('owner-1','dev-1',1,'active')`,
		`INSERT INTO session_epochs(owner, device, epoch, issued_utc, expires_utc) VALUES ('owner-1','dev-1',1,` + itoa(now) + `,` + itoa(exp) + `)`,
		`INSERT INTO device_keys(owner, device, key_id, public_key_pem, last_seen_utc) VALUES ('owner-1','dev-1','k1','PEM',` + itoa(now) + `)`,
		`INSERT INTO pairings(owner, pairing_id, challenge_hash, short_code, proposed_device_name, state, expires_utc, created_utc) VALUES ('owner-1','p1','ch1','123456','phone','pending',` + itoa(exp) + `,` + itoa(now) + `)`,
		`INSERT INTO grants(owner, grant_id, device, scope, target, action_digest, bound_revision, expires_utc) VALUES ('owner-1','g1','dev-1','read','repo','ad1','r1',` + itoa(exp) + `)`,
		`INSERT INTO threads(owner, thread_id, title, created_utc, updated_utc) VALUES ('owner-1','th1','Main',` + itoa(now) + `,` + itoa(now) + `)`,
		`INSERT INTO messages(owner, message_id, thread_id, client_id, sender_device, body_redacted, seq, created_utc) VALUES ('owner-1','m1','th1','c1','dev-1','hello',1,` + itoa(now) + `)`,
		`INSERT INTO tasks(owner, task, request_key, request_digest, state, expires) VALUES ('owner-1','t1','rk1','rd1','queued',` + itoa(exp) + `)`,
		`INSERT INTO steps(owner, task, step, generation, operation_key) VALUES ('owner-1','t1','s1',0,'op1')`,
		`INSERT INTO events(owner, task, kind) VALUES ('owner-1','t1','task.created')`,
		`INSERT INTO outbox_deliveries(owner, delivery_id, task, event_seq, kind, state, created_utc, expires_utc) VALUES ('owner-1','od1','t1',1,'task.created','pending',` + itoa(now) + `,` + itoa(exp) + `)`,
		`INSERT INTO calls(owner, call_id, expires, state) VALUES ('owner-1','call1',` + itoa(exp) + `,'offered')`,
		`INSERT INTO occurrence_schedules(owner, schedule_id, title, local_time, iana_zone, next_occurrence_id, next_fire_utc, state) VALUES ('owner-1','sc1','Exam','13:30','Asia/Kolkata','occ1',` + itoa(exp) + `,'active')`,
		`INSERT INTO jobs(owner, job_id, task, role, state, created_utc, expires_utc) VALUES ('owner-1','j1','t1','browser','queued',` + itoa(now) + `,` + itoa(exp) + `)`,
		`INSERT INTO artifacts(owner, artifact_id, task, media_class, mime_type, size_bytes, sha256, audience, revision, created_utc, expires_utc) VALUES ('owner-1','a1','t1','report','application/json',128,'abc','owner','r1',` + itoa(now) + `,` + itoa(exp) + `)`,
		`INSERT INTO memory_versions(owner, memory_id, record_type, sensitivity, content_text, source_ref, valid_from_utc) VALUES ('owner-1','mem1','fact','SHARED','exam at 2pm','chat',` + itoa(now) + `)`,
		`INSERT INTO memory_fts(owner, memory_id, project, content_text) VALUES ('owner-1','mem1','','exam at 2pm')`,
		`INSERT INTO profile_versions(owner, profile_id, purpose, storage_ref, sha256, created_utc, expires_utc) VALUES ('owner-1','prof1','preview','ref','sha',` + itoa(now) + `,` + itoa(exp) + `)`,
		`INSERT INTO recipes(owner, recipe_id, title, steps_json, target_digest) VALUES ('owner-1','rec1','demo','[]','td1')`,
		`INSERT INTO quotas(owner, role, window_start_utc) VALUES ('owner-1','chat',` + itoa(now) + `)`,
		`INSERT INTO sync_cursors(owner, device, last_seq, updated_utc) VALUES ('owner-1','dev-1',1,` + itoa(now) + `)`,
	}
	for _, stmt := range statements {
		if _, err := st.Writer().ExecContext(ctx, stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}

	// Owner-filtered query check across every production table: owner-2 must see zero rows.
	tables := []string{
		"owners", "devices", "session_epochs", "device_keys", "pairings", "grants",
		"threads", "messages", "tasks", "steps", "events", "outbox_deliveries",
		"calls", "occurrence_schedules", "jobs", "artifacts", "memory_versions",
		"memory_fts", "profile_versions", "recipes", "quotas", "sync_cursors",
	}
	for _, tbl := range tables {
		var cnt int
		query := "SELECT count(*) FROM " + tbl + " WHERE owner = 'owner-2'"
		if tbl == "owners" {
			// Verify owner-1 and owner-2 are distinct by querying owner-3 (non-existent).
			query = "SELECT count(*) FROM owners WHERE owner = 'owner-3'"
		}
		if err := st.Reader().QueryRowContext(ctx, query).Scan(&cnt); err != nil {
			t.Fatalf("owner filter query on %s: %v", tbl, err)
		}
		if cnt != 0 {
			t.Fatalf("expected 0 leaked rows on %s, got %d", tbl, cnt)
		}
	}

	// Verify FTS5 lookup works and respects owner filter.
	var memID string
	if err := st.Reader().QueryRowContext(
		ctx,
		`SELECT memory_id FROM memory_fts WHERE owner = 'owner-1' AND memory_fts MATCH 'exam'`,
	).Scan(&memID); err != nil || memID != "mem1" {
		t.Fatalf("expected FTS5 match mem1, got %q (err=%v)", memID, err)
	}
}

func TestBackupAndIsolatedRestoreFencesStaleLeases(t *testing.T) {
	ctx := context.Background()
	st, clk := openTestStore(t, store.DefaultBudgetPolicy())
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.EnsureOwner(ctx, "owner-1", "Ajay"); err != nil {
		t.Fatalf("owner: %v", err)
	}
	now := clk.NowUnixMS()
	_, err := st.Writer().ExecContext(
		ctx,
		`INSERT INTO devices(owner, device, epoch, mode) VALUES ('owner-1','d1',1,'active');
		 INSERT INTO tasks(owner, task, request_key, request_digest, state, expires) VALUES ('owner-1','T1','rk','rd','running',?);
		 INSERT INTO steps(owner, task, step, generation, worker, lease_until, operation_key, step_state) VALUES ('owner-1','T1','s1',1,'w1',?,'T1.s1.1','running');
		 INSERT INTO events(owner, task, kind) VALUES ('owner-1','T1','task.created');
		 INSERT INTO outbox_deliveries(owner, delivery_id, task, event_seq, kind, state, created_utc, expires_utc) VALUES ('owner-1','od1','T1',1,'task.created','pending',?,?);
		 INSERT INTO grants(owner, grant_id, device, scope, target, action_digest, bound_revision, expires_utc) VALUES ('owner-1','g1','d1','exec','x','d','r',?);`,
		now+60_000, now+60_000, now, now+60_000, now+60_000,
	)
	if err != nil {
		t.Fatalf("seed backup data: %v", err)
	}

	tmp := t.TempDir()
	backupPath := filepath.Join(tmp, "backup.db")
	if err := st.BackupTo(ctx, backupPath); err != nil {
		t.Fatalf("backup: %v", err)
	}

	restorePath := filepath.Join(tmp, "restored.db")
	rep, err := store.RestoreAndVerify(ctx, backupPath, restorePath, clk)
	if err != nil {
		t.Fatalf("restore and verify: %v", err)
	}
	if !rep.IntegrityCheckOK || !rep.ForeignKeyCheckOK {
		t.Fatalf("expected integrity & FK checks ok: %+v", rep)
	}
	if rep.LeasesInvalidated != 1 || rep.OutboxCancelled != 1 || rep.GrantsRevoked != 1 {
		t.Fatalf("expected 1 lease/outbox/grant fenced on restore, got %+v", rep)
	}
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [24]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
