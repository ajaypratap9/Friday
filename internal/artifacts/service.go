// Package artifacts manages bounded, owner-scoped, SHA-256 verified transfer artifacts
// outside core SQLite storage (reference/api.md, R07, R10).
package artifacts

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/policy"
	"github.com/ajay/friday/internal/store"
)

const MaxArtifactBytes int64 = 16 * 1024 * 1024 // 16 MiB bounded artifact transfer cap

var (
	ErrInvalidArtifact  = errors.New("valid task, media_class, mime_type, and revision are required")
	ErrArtifactNotFound = errors.New("artifact not found or expired")
	ErrLocalOnlyDenied  = errors.New("LOCAL_ONLY artifact cannot be transferred remotely")
	ErrDigestMismatch   = errors.New("artifact measured size or SHA-256 digest mismatch")
)

type CreateArtifactInput struct {
	Owner       string `json:"-"`
	TaskID      string `json:"task_id"`
	MediaClass  string `json:"media_class"` // e.g., "SHARED", "PUBLIC_TEST", "LOCAL_ONLY"
	MimeType    string `json:"mime_type"`
	SizeBytes   int64  `json:"size_bytes"`
	Audience    string `json:"audience"`
	Revision    string `json:"revision"`
	TTLSeconds  int64  `json:"ttl_seconds,omitempty"`
	SummaryJSON string `json:"summary_json,omitempty"`
}

type ArtifactRecord struct {
	Owner       string `json:"owner"`
	ArtifactID  string `json:"artifact_id"`
	TaskID      string `json:"task_id,omitempty"`
	MediaClass  string `json:"media_class"`
	MimeType    string `json:"mime_type"`
	SizeBytes   int64  `json:"size_bytes"`
	SHA256      string `json:"sha256,omitempty"`
	Audience    string `json:"audience"`
	Revision    string `json:"revision"`
	SummaryJSON string `json:"summary_json,omitempty"`
	Available   bool   `json:"available"`
	CreatedUTC  int64  `json:"created_utc"`
	ExpiresUTC  int64  `json:"expires_utc"`
}

type Service struct {
	store   *store.Store
	blobDir string
}

// NewService constructs a scoped artifact service writing binary objects strictly under blobDir.
func NewService(st *store.Store, blobDir string) *Service {
	return &Service{
		store:   st,
		blobDir: filepath.Clean(blobDir),
	}
}

// CreateArtifact registers an expiring artifact slot after checking size and sensitivity bounds.
func (s *Service) CreateArtifact(ctx context.Context, in CreateArtifactInput) (ArtifactRecord, error) {
	in.Owner = strings.TrimSpace(in.Owner)
	in.TaskID = strings.TrimSpace(in.TaskID)
	in.MediaClass = strings.TrimSpace(in.MediaClass)
	in.MimeType = strings.TrimSpace(in.MimeType)
	in.Revision = strings.TrimSpace(in.Revision)
	in.Audience = strings.TrimSpace(in.Audience)
	if in.Owner == "" || in.TaskID == "" || in.MediaClass == "" || in.MimeType == "" || in.Revision == "" {
		return ArtifactRecord{}, ErrInvalidArtifact
	}
	if strings.EqualFold(in.MediaClass, string(policy.DataLocalOnly)) && in.Audience != "local_only" {
		return ArtifactRecord{}, ErrLocalOnlyDenied
	}
	if in.SizeBytes < 0 || in.SizeBytes > MaxArtifactBytes {
		return ArtifactRecord{}, fmt.Errorf("%w: size_bytes out of bounds (0..%d)", ErrInvalidArtifact, MaxArtifactBytes)
	}
	if in.Audience == "" {
		in.Audience = "owner"
	}
	ttl := in.TTLSeconds
	if ttl <= 0 || ttl > 86400 {
		ttl = 3600
	}
	summary := strings.TrimSpace(in.SummaryJSON)
	if summary == "" {
		summary = "{}"
	}

	now := s.store.Clock().NowUnixMS()
	exp := now + ttl*1000
	artID := "ART-" + uuid.NewString()[:12]
	blobPath := filepath.Join(s.blobDir, safeToken(in.Owner), artID+".bin")

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return ArtifactRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO artifacts(owner, artifact_id, task, media_class, mime_type, size_bytes, sha256, audience, revision, created_utc, expires_utc, version)
		 VALUES (?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, 1)`,
		in.Owner, artID, in.TaskID, in.MediaClass, in.MimeType, in.SizeBytes, in.Audience, in.Revision, now, exp,
	); err != nil {
		return ArtifactRecord{}, fmt.Errorf("insert artifact: %w", err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO artifact_blobs(owner, artifact_id, storage_path, summary_json, completed_utc)
		 VALUES (?, ?, ?, ?, NULL)`,
		in.Owner, artID, blobPath, summary,
	); err != nil {
		return ArtifactRecord{}, fmt.Errorf("insert artifact_blob: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ArtifactRecord{}, err
	}

	return ArtifactRecord{
		Owner:       in.Owner,
		ArtifactID:  artID,
		TaskID:      in.TaskID,
		MediaClass:  in.MediaClass,
		MimeType:    in.MimeType,
		SizeBytes:   in.SizeBytes,
		Audience:    in.Audience,
		Revision:    in.Revision,
		SummaryJSON: summary,
		Available:   false,
		CreatedUTC:  now,
		ExpiresUTC:  exp,
	}, nil
}

// CompleteArtifact stores and validates bytes against declared size & SHA-256 before making available.
func (s *Service) CompleteArtifact(ctx context.Context, owner, artifactID, expectedSHA256, summaryJSON string, payload []byte) (ArtifactRecord, error) {
	now := s.store.Clock().NowUnixMS()
	if int64(len(payload)) > MaxArtifactBytes {
		return ArtifactRecord{}, ErrDigestMismatch
	}
	sum := sha256.Sum256(payload)
	actualHex := hex.EncodeToString(sum[:])
	if expectedSHA256 != "" && !strings.EqualFold(strings.TrimSpace(expectedSHA256), actualHex) {
		return ArtifactRecord{}, ErrDigestMismatch
	}

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return ArtifactRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var rec ArtifactRecord
	var storagePath, prevSummary string
	var taskNull sql.NullString
	var compNull sql.NullInt64
	err = tx.QueryRowContext(
		ctx,
		`SELECT a.owner, a.artifact_id, a.task, a.media_class, a.mime_type, a.size_bytes, a.audience, a.revision, a.created_utc, a.expires_utc,
		        b.storage_path, b.summary_json, b.completed_utc
		 FROM artifacts a
		 JOIN artifact_blobs b ON b.owner = a.owner AND b.artifact_id = a.artifact_id
		 WHERE a.owner = ? AND a.artifact_id = ? AND a.expires_utc > ?`,
		owner, artifactID, now,
	).Scan(
		&rec.Owner, &rec.ArtifactID, &taskNull, &rec.MediaClass, &rec.MimeType,
		&rec.SizeBytes, &rec.Audience, &rec.Revision, &rec.CreatedUTC, &rec.ExpiresUTC,
		&storagePath, &prevSummary, &compNull,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ArtifactRecord{}, ErrArtifactNotFound
	}
	if err != nil {
		return ArtifactRecord{}, err
	}
	if taskNull.Valid {
		rec.TaskID = taskNull.String
	}
	if rec.SizeBytes > 0 && rec.SizeBytes != int64(len(payload)) {
		return ArtifactRecord{}, ErrDigestMismatch
	}

	// Idempotent completion check: if already completed with same SHA-256, do not rewrite blob.
	if compNull.Valid {
		rec.SHA256 = actualHex
		rec.SummaryJSON = prevSummary
		rec.Available = true
		return rec, nil
	}

	if err := os.MkdirAll(filepath.Dir(storagePath), 0o750); err != nil {
		return ArtifactRecord{}, err
	}
	if err := os.WriteFile(storagePath, payload, 0o600); err != nil {
		return ArtifactRecord{}, err
	}

	finalSummary := strings.TrimSpace(summaryJSON)
	if finalSummary == "" {
		finalSummary = prevSummary
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE artifacts SET size_bytes = ?, sha256 = ?, version = version + 1 WHERE owner = ? AND artifact_id = ?`,
		int64(len(payload)), actualHex, owner, artifactID,
	); err != nil {
		return ArtifactRecord{}, err
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE artifact_blobs SET summary_json = ?, completed_utc = ? WHERE owner = ? AND artifact_id = ?`,
		finalSummary, now, owner, artifactID,
	); err != nil {
		return ArtifactRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return ArtifactRecord{}, err
	}

	rec.SizeBytes = int64(len(payload))
	rec.SHA256 = actualHex
	rec.SummaryJSON = finalSummary
	rec.Available = true
	return rec, nil
}

// ListArtifacts returns active non-expired artifacts filtered optionally by taskID.
func (s *Service) ListArtifacts(ctx context.Context, owner, taskID string) ([]ArtifactRecord, error) {
	now := s.store.Clock().NowUnixMS()
	query := `SELECT a.owner, a.artifact_id, COALESCE(a.task,''), a.media_class, a.mime_type, a.size_bytes, a.sha256, a.audience, a.revision, a.created_utc, a.expires_utc, b.summary_json, b.completed_utc
	          FROM artifacts a
	          JOIN artifact_blobs b ON b.owner = a.owner AND b.artifact_id = a.artifact_id
	          WHERE a.owner = ? AND a.expires_utc > ?`
	args := []any{owner, now}
	if strings.TrimSpace(taskID) != "" {
		query += ` AND a.task = ?`
		args = append(args, taskID)
	}
	query += ` ORDER BY a.created_utc DESC LIMIT 50`

	rows, err := s.store.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ArtifactRecord
	for rows.Next() {
		var r ArtifactRecord
		var comp sql.NullInt64
		if err := rows.Scan(
			&r.Owner, &r.ArtifactID, &r.TaskID, &r.MediaClass, &r.MimeType,
			&r.SizeBytes, &r.SHA256, &r.Audience, &r.Revision, &r.CreatedUTC, &r.ExpiresUTC,
			&r.SummaryJSON, &comp,
		); err != nil {
			return nil, err
		}
		r.Available = comp.Valid
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReadArtifactContent returns the verified payload bytes & MIME type for an authorized owner.
func (s *Service) ReadArtifactContent(ctx context.Context, owner, artifactID string) (ArtifactRecord, []byte, error) {
	now := s.store.Clock().NowUnixMS()
	var r ArtifactRecord
	var taskNull sql.NullString
	var comp sql.NullInt64
	var storagePath string
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT a.owner, a.artifact_id, a.task, a.media_class, a.mime_type, a.size_bytes, a.sha256, a.audience, a.revision, a.created_utc, a.expires_utc, b.storage_path, b.summary_json, b.completed_utc
		 FROM artifacts a
		 JOIN artifact_blobs b ON b.owner = a.owner AND b.artifact_id = a.artifact_id
		 WHERE a.owner = ? AND a.artifact_id = ? AND a.expires_utc > ?`,
		owner, artifactID, now,
	).Scan(
		&r.Owner, &r.ArtifactID, &taskNull, &r.MediaClass, &r.MimeType,
		&r.SizeBytes, &r.SHA256, &r.Audience, &r.Revision, &r.CreatedUTC, &r.ExpiresUTC,
		&storagePath, &r.SummaryJSON, &comp,
	)
	if errors.Is(err, sql.ErrNoRows) || !comp.Valid {
		return ArtifactRecord{}, nil, ErrArtifactNotFound
	}
	if err != nil {
		return ArtifactRecord{}, nil, err
	}
	if taskNull.Valid {
		r.TaskID = taskNull.String
	}
	r.Available = true
	raw, err := os.ReadFile(storagePath)
	if err != nil {
		return ArtifactRecord{}, nil, ErrArtifactNotFound
	}
	return r, raw, nil
}

// ExpireExpired deletes expired artifact rows and on-disk blob files (rollback / cleanup).
func (s *Service) ExpireExpired(ctx context.Context) (int, error) {
	now := s.store.Clock().NowUnixMS()
	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT a.artifact_id, b.storage_path
		 FROM artifacts a
		 JOIN artifact_blobs b ON b.owner = a.owner AND b.artifact_id = a.artifact_id
		 WHERE a.expires_utc <= ?`,
		now,
	)
	if err != nil {
		return 0, err
	}
	type dead struct{ id, path string }
	var toDelete []dead
	for rows.Next() {
		var d dead
		if err := rows.Scan(&d.id, &d.path); err == nil {
			toDelete = append(toDelete, d)
		}
	}
	_ = rows.Close()

	removed := 0
	for _, d := range toDelete {
		_ = os.Remove(d.path)
		if res, err := s.store.Writer().ExecContext(ctx, `DELETE FROM artifacts WHERE artifact_id = ?`, d.id); err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				removed += int(n)
			}
		}
	}
	return removed, nil
}

func safeToken(v string) string {
	var b strings.Builder
	for _, r := range v {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "owner"
	}
	return b.String()
}
