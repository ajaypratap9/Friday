// Package memory implements versioned six-type owner memory, write governance,
// two-pass FTS5 + multilingual semantic retrieval, and tombstone propagation (Phase 8).
package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/policy"
	"github.com/ajay/friday/internal/store"
)

type RecordType string

const (
	TypeWorking    RecordType = "working"
	TypeEpisode    RecordType = "episode"
	TypeFact       RecordType = "fact"
	TypeProcedure  RecordType = "procedure"
	TypeCommitment RecordType = "commitment"
	TypePreference RecordType = "preference"
)

type CandidateStatus string

const (
	StatusApproved      CandidateStatus = "approved"
	StatusPendingReview CandidateStatus = "pending_review"
	StatusRejected      CandidateStatus = "rejected"
)

var (
	ErrInvalidMemory         = errors.New("owner, valid record_type, valid sensitivity, and non-empty content are required")
	ErrNotFound              = errors.New("memory record not found")
	ErrTombstoned            = errors.New("memory record was forgotten and tombstoned")
	ErrVersionConflict       = errors.New("memory version conflict")
	ErrUntrustedWriteBlocked = errors.New("untrusted content cannot modify identity, permissions, quiet hours, or preferences")
	ErrSecretInMemory        = errors.New("potential secret blocked from memory storage")
)

// MemoryRecord is a complete versioned memory item with provenance and governance metadata.
type MemoryRecord struct {
	Owner           string           `json:"owner"`
	MemoryID        string           `json:"memory_id"`
	RecordType      RecordType       `json:"record_type"`
	Project         string           `json:"project,omitempty"`
	DeviceScope     string           `json:"device_scope,omitempty"`
	Sensitivity     policy.DataClass `json:"sensitivity"`
	ContentText     string           `json:"content_text"`
	SourceRef       string           `json:"source_ref"`
	ValidFromUTC    int64            `json:"valid_from_utc"`
	ValidUntilUTC   *int64           `json:"valid_until_utc,omitempty"`
	TombstonedUTC   *int64           `json:"tombstoned_utc,omitempty"`
	Version         int64            `json:"version"`
	Pinned          bool             `json:"pinned"`
	CandidateStatus CandidateStatus  `json:"candidate_status"`
	SupersededBy    string           `json:"superseded_by,omitempty"`
	Aliases         []string         `json:"aliases,omitempty"`
	UpdatedUTC      int64            `json:"updated_utc"`
}

// WriteInput captures governed inputs for creating or updating memory records.
type WriteInput struct {
	Owner              string           `json:"-"`
	MemoryID           string           `json:"memory_id,omitempty"`
	RecordType         RecordType       `json:"record_type"`
	Project            string           `json:"project,omitempty"`
	DeviceScope        string           `json:"device_scope,omitempty"`
	Sensitivity        policy.DataClass `json:"sensitivity"`
	ContentText        string           `json:"content_text"`
	SourceRef          string           `json:"source_ref"`
	ValidFromUTC       int64            `json:"valid_from_utc,omitempty"`
	ValidUntilUTC      *int64           `json:"valid_until_utc,omitempty"`
	Pinned             bool             `json:"pinned,omitempty"`
	Aliases            []string         `json:"aliases,omitempty"`
	PrivateSession     bool             `json:"private_session,omitempty"`
	SourceUntrusted    bool             `json:"source_untrusted,omitempty"`
	InferredCandidate  bool             `json:"inferred_candidate,omitempty"`
	SupersedesID       string           `json:"supersedes_id,omitempty"`
	ExplicitCorrection bool             `json:"explicit_correction,omitempty"`
}

// WriteResult reports whether durable state changed or was suppressed (e.g. private session).
type WriteResult struct {
	Recorded       bool          `json:"recorded"`
	SkippedReason  string        `json:"skipped_reason,omitempty"`
	SupersededIDs  []string      `json:"superseded_ids,omitempty"`
	Record         *MemoryRecord `json:"record,omitempty"`
}

// ExportBundle is the owner-requested portable memory snapshot with backup window disclosure.
type ExportBundle struct {
	Owner                string         `json:"owner"`
	ExportedUTC          int64          `json:"exported_utc"`
	ActiveRecords        []MemoryRecord `json:"active_records"`
	TombstonedIDs        []string       `json:"tombstoned_ids"`
	BackupRetentionNote  string         `json:"backup_retention_note"`
}

// Service manages memory writes, conflict-checked edits, candidate approval, retrieval, and forgetting.
type Service struct {
	store *store.Store
}

// NewService constructs a memory Service backed by st.
func NewService(st *store.Store) *Service {
	return &Service{store: st}
}

// Write validates write policies and atomically records approved memories or pending candidates.
func (s *Service) Write(ctx context.Context, in WriteInput) (WriteResult, error) {
	in.Owner = strings.TrimSpace(in.Owner)
	in.ContentText = strings.TrimSpace(in.ContentText)
	in.SourceRef = strings.TrimSpace(in.SourceRef)
	in.Project = strings.TrimSpace(in.Project)
	in.DeviceScope = strings.TrimSpace(in.DeviceScope)

	if in.PrivateSession {
		return WriteResult{
			Recorded:      false,
			SkippedReason: "private_session_no_durable_memory",
		}, nil
	}
	if in.Owner == "" || !validRecordType(in.RecordType) || !validSensitivity(in.Sensitivity) || in.ContentText == "" {
		return WriteResult{}, ErrInvalidMemory
	}
	if policy.ContainsPotentialSecret(in.ContentText) {
		return WriteResult{}, ErrSecretInMemory
	}
	if in.SourceUntrusted && touchesProtectedGovernance(in.RecordType, in.ContentText) {
		return WriteResult{}, ErrUntrustedWriteBlocked
	}
	if in.SourceRef == "" {
		in.SourceRef = "owner:direct"
	}

	now := s.store.Clock().NowUnixMS()
	validFrom := in.ValidFromUTC
	if validFrom <= 0 {
		validFrom = now
	}
	var validUntil = in.ValidUntilUTC
	if in.RecordType == TypeWorking && validUntil == nil {
		// Working context expires automatically after 4 hours unless explicitly specified.
		exp := validFrom + 4*3600*1000
		validUntil = &exp
	}

	memID := strings.TrimSpace(in.MemoryID)
	if memID == "" {
		memID = "MEM-" + uuid.NewString()[:12]
	}

	status := StatusApproved
	if in.InferredCandidate {
		status = StatusPendingReview
	}

	aliases := normalizeAliases(in.Aliases)
	aliasesJSON, _ := json.Marshal(aliases)

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return WriteResult{}, err
	}
	defer func() { _ = tx.Rollback() }()

	// Never allow writing onto a tombstoned memory_id.
	var tombTS int64
	if err := tx.QueryRowContext(
		ctx,
		`SELECT tombstoned_utc FROM memory_tombstones WHERE owner = ? AND memory_id = ?`,
		in.Owner, memID,
	).Scan(&tombTS); err == nil {
		return WriteResult{}, ErrTombstoned
	} else if !errors.Is(err, sql.ErrNoRows) {
		return WriteResult{}, err
	}

	var supersededIDs []string
	if in.SupersedesID != "" && status == StatusApproved {
		if ok, err := supersedeInTx(ctx, tx, in.Owner, in.SupersedesID, memID, now); err != nil {
			return WriteResult{}, err
		} else if ok {
			supersededIDs = append(supersededIDs, in.SupersedesID)
		}
	} else if in.ExplicitCorrection && status == StatusApproved && in.Project != "" {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT mv.memory_id
			 FROM memory_versions mv
			 JOIN memory_meta mm ON mm.owner = mv.owner AND mm.memory_id = mv.memory_id
			 WHERE mv.owner = ? AND mv.record_type = ? AND mv.project = ?
			   AND mv.tombstoned_utc IS NULL AND (mv.valid_until_utc IS NULL OR mv.valid_until_utc > ?)
			   AND mm.candidate_status = 'approved' AND mm.superseded_by = ''`,
			in.Owner, string(in.RecordType), in.Project, now,
		)
		if err != nil {
			return WriteResult{}, err
		}
		var toSupersede []string
		for rows.Next() {
			var oldID string
			if err := rows.Scan(&oldID); err == nil && oldID != memID {
				toSupersede = append(toSupersede, oldID)
			}
		}
		_ = rows.Close()
		for _, oldID := range toSupersede {
			if ok, err := supersedeInTx(ctx, tx, in.Owner, oldID, memID, now); err != nil {
				return WriteResult{}, err
			} else if ok {
				supersededIDs = append(supersededIDs, oldID)
			}
		}
	}

	var validUntilArg sql.NullInt64
	if validUntil != nil {
		validUntilArg = sql.NullInt64{Int64: *validUntil, Valid: true}
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO memory_versions(owner, memory_id, record_type, project, sensitivity, content_text, source_ref, valid_from_utc, valid_until_utc, tombstoned_utc, version)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, 1)`,
		in.Owner, memID, string(in.RecordType), in.Project, string(in.Sensitivity),
		in.ContentText, in.SourceRef, validFrom, validUntilArg,
	); err != nil {
		return WriteResult{}, fmt.Errorf("insert memory version: %w", err)
	}

	pinnedInt := 0
	if in.Pinned {
		pinnedInt = 1
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO memory_meta(owner, memory_id, device_scope, pinned, candidate_status, superseded_by, aliases_json, updated_utc)
		 VALUES (?, ?, ?, ?, ?, '', ?, ?)`,
		in.Owner, memID, in.DeviceScope, pinnedInt, string(status), string(aliasesJSON), now,
	); err != nil {
		return WriteResult{}, fmt.Errorf("insert memory meta: %w", err)
	}

	if status == StatusApproved {
		if err := upsertSearchArtifactsTx(ctx, tx, in.Owner, memID, in.Project, in.ContentText, aliases, now); err != nil {
			return WriteResult{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return WriteResult{}, err
	}

	rec := MemoryRecord{
		Owner:           in.Owner,
		MemoryID:        memID,
		RecordType:      in.RecordType,
		Project:         in.Project,
		DeviceScope:     in.DeviceScope,
		Sensitivity:     in.Sensitivity,
		ContentText:     in.ContentText,
		SourceRef:       in.SourceRef,
		ValidFromUTC:    validFrom,
		ValidUntilUTC:   validUntil,
		Version:         1,
		Pinned:          in.Pinned,
		CandidateStatus: status,
		Aliases:         aliases,
		UpdatedUTC:      now,
	}
	return WriteResult{
		Recorded:      true,
		SupersededIDs: supersededIDs,
		Record:        &rec,
	}, nil
}

// Edit updates content or aliases of an active memory with optimistic version checks.
func (s *Service) Edit(ctx context.Context, owner, memoryID string, expectedVersion int64, newContent string, newAliases []string) (MemoryRecord, error) {
	var zero MemoryRecord
	newContent = strings.TrimSpace(newContent)
	if owner == "" || memoryID == "" || newContent == "" {
		return zero, ErrInvalidMemory
	}
	if policy.ContainsPotentialSecret(newContent) {
		return zero, ErrSecretInMemory
	}

	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return zero, err
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := readRecordTx(ctx, tx, owner, memoryID)
	if err != nil {
		return zero, err
	}
	if expectedVersion > 0 && rec.Version != expectedVersion {
		return zero, ErrVersionConflict
	}

	aliases := rec.Aliases
	if newAliases != nil {
		aliases = normalizeAliases(newAliases)
	}
	aliasesJSON, _ := json.Marshal(aliases)
	newVer := rec.Version + 1

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE memory_versions SET content_text = ?, version = ? WHERE owner = ? AND memory_id = ?`,
		newContent, newVer, owner, memoryID,
	); err != nil {
		return zero, err
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE memory_meta SET aliases_json = ?, updated_utc = ? WHERE owner = ? AND memory_id = ?`,
		string(aliasesJSON), now, owner, memoryID,
	); err != nil {
		return zero, err
	}

	if rec.CandidateStatus == StatusApproved && rec.SupersededBy == "" {
		if err := upsertSearchArtifactsTx(ctx, tx, owner, memoryID, rec.Project, newContent, aliases, now); err != nil {
			return zero, err
		}
	}

	if err := tx.Commit(); err != nil {
		return zero, err
	}
	rec.ContentText = newContent
	rec.Aliases = aliases
	rec.Version = newVer
	rec.UpdatedUTC = now
	return rec, nil
}

// Pin toggles the pin flag on a memory record cleanly.
func (s *Service) Pin(ctx context.Context, owner, memoryID string, pinned bool) (MemoryRecord, error) {
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return MemoryRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := readRecordTx(ctx, tx, owner, memoryID)
	if err != nil {
		return MemoryRecord{}, err
	}
	pinInt := 0
	if pinned {
		pinInt = 1
	}
	newVer := rec.Version + 1
	if _, err := tx.ExecContext(ctx, `UPDATE memory_versions SET version = ? WHERE owner = ? AND memory_id = ?`, newVer, owner, memoryID); err != nil {
		return MemoryRecord{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE memory_meta SET pinned = ?, updated_utc = ? WHERE owner = ? AND memory_id = ?`, pinInt, now, owner, memoryID); err != nil {
		return MemoryRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return MemoryRecord{}, err
	}
	rec.Pinned = pinned
	rec.Version = newVer
	rec.UpdatedUTC = now
	return rec, nil
}

// ReviewCandidate approves or rejects a model-inferred memory candidate before it can rank.
func (s *Service) ReviewCandidate(ctx context.Context, owner, memoryID string, approve bool) (MemoryRecord, error) {
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return MemoryRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := readRecordTx(ctx, tx, owner, memoryID)
	if err != nil {
		return MemoryRecord{}, err
	}
	nextStatus := StatusRejected
	if approve {
		nextStatus = StatusApproved
	}
	newVer := rec.Version + 1
	if _, err := tx.ExecContext(ctx, `UPDATE memory_versions SET version = ? WHERE owner = ? AND memory_id = ?`, newVer, owner, memoryID); err != nil {
		return MemoryRecord{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE memory_meta SET candidate_status = ?, updated_utc = ? WHERE owner = ? AND memory_id = ?`, string(nextStatus), now, owner, memoryID); err != nil {
		return MemoryRecord{}, err
	}
	if approve {
		if err := upsertSearchArtifactsTx(ctx, tx, owner, memoryID, rec.Project, rec.ContentText, rec.Aliases, now); err != nil {
			return MemoryRecord{}, err
		}
	} else {
		_, _ = tx.ExecContext(ctx, `DELETE FROM memory_fts WHERE owner = ? AND memory_id = ?`, owner, memoryID)
		_, _ = tx.ExecContext(ctx, `DELETE FROM memory_embeddings WHERE owner = ? AND memory_id = ?`, owner, memoryID)
	}
	if err := tx.Commit(); err != nil {
		return MemoryRecord{}, err
	}
	rec.CandidateStatus = nextStatus
	rec.Version = newVer
	rec.UpdatedUTC = now
	return rec, nil
}

// Forget removes an unwanted memory, propagates tombstones to FTS5, embeddings, and sync stream (P08-04).
func (s *Service) Forget(ctx context.Context, owner, memoryID string, expectedVersion int64, reason string) error {
	if owner == "" || memoryID == "" {
		return ErrInvalidMemory
	}
	if strings.TrimSpace(reason) == "" {
		reason = "user_forget_everywhere"
	}
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// Idempotent if already tombstoned.
	var prevTomb int64
	if err := tx.QueryRowContext(
		ctx,
		`SELECT tombstoned_utc FROM memory_tombstones WHERE owner = ? AND memory_id = ?`,
		owner, memoryID,
	).Scan(&prevTomb); err == nil {
		_, _ = tx.ExecContext(ctx, `DELETE FROM memory_fts WHERE owner = ? AND memory_id = ?`, owner, memoryID)
		_, _ = tx.ExecContext(ctx, `DELETE FROM memory_embeddings WHERE owner = ? AND memory_id = ?`, owner, memoryID)
		_, _ = tx.ExecContext(ctx, `DELETE FROM memory_versions WHERE owner = ? AND memory_id = ?`, owner, memoryID)
		return tx.Commit()
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	var curVer int64
	err = tx.QueryRowContext(
		ctx,
		`SELECT version FROM memory_versions WHERE owner = ? AND memory_id = ?`,
		owner, memoryID,
	).Scan(&curVer)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if expectedVersion > 0 && curVer != expectedVersion {
		return ErrVersionConflict
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO memory_tombstones(owner, memory_id, tombstoned_utc, reason) VALUES (?, ?, ?, ?)
		 ON CONFLICT(owner, memory_id) DO UPDATE SET tombstoned_utc = excluded.tombstoned_utc, reason = excluded.reason`,
		owner, memoryID, now, reason,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM memory_fts WHERE owner = ? AND memory_id = ?`, owner, memoryID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM memory_embeddings WHERE owner = ? AND memory_id = ?`, owner, memoryID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM memory_versions WHERE owner = ? AND memory_id = ?`, owner, memoryID); err != nil {
		return err
	}

	payload, _ := json.Marshal(map[string]any{
		"memory_id":      memoryID,
		"tombstoned_utc": now,
		"reason":         reason,
	})
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO sync_events(owner, kind, entity_id, thread_id, payload_json, created_utc)
		 VALUES (?, 'memory.forgotten', ?, '', ?, ?)`,
		owner, memoryID, string(payload), now,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// ReconcileRemoteTombstones removes any locally cached copies, snippets, and embeddings
// for IDs forgotten on another device while offline (P08-04).
func (s *Service) ReconcileRemoteTombstones(ctx context.Context, owner string, tombstonedIDs []string) (int, error) {
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	removed := 0
	for _, memID := range tombstonedIDs {
		memID = strings.TrimSpace(memID)
		if memID == "" {
			continue
		}
		_, _ = tx.ExecContext(
			ctx,
			`INSERT INTO memory_tombstones(owner, memory_id, tombstoned_utc, reason) VALUES (?, ?, ?, 'remote_sync_tombstone')
			 ON CONFLICT(owner, memory_id) DO NOTHING`,
			owner, memID, now,
		)
		_, _ = tx.ExecContext(ctx, `DELETE FROM memory_fts WHERE owner = ? AND memory_id = ?`, owner, memID)
		_, _ = tx.ExecContext(ctx, `DELETE FROM memory_embeddings WHERE owner = ? AND memory_id = ?`, owner, memID)
		res, err := tx.ExecContext(ctx, `DELETE FROM memory_versions WHERE owner = ? AND memory_id = ?`, owner, memID)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			removed += int(n)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return removed, nil
}

// RebuildSearchIndex wipes FTS/embeddings and rebuilds solely from approved active records.
func (s *Service) RebuildSearchIndex(ctx context.Context, owner string) (int, error) {
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM memory_fts WHERE owner = ?`, owner); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM memory_embeddings WHERE owner = ?`, owner); err != nil {
		return 0, err
	}

	rows, err := tx.QueryContext(
		ctx,
		`SELECT mv.memory_id, mv.project, mv.content_text, mm.aliases_json
		 FROM memory_versions mv
		 JOIN memory_meta mm ON mm.owner = mv.owner AND mm.memory_id = mv.memory_id
		 WHERE mv.owner = ? AND mv.tombstoned_utc IS NULL AND mm.candidate_status = 'approved'
		   AND mm.superseded_by = '' AND (mv.valid_until_utc IS NULL OR mv.valid_until_utc > ?)`,
		owner, now,
	)
	if err != nil {
		return 0, err
	}
	type item struct {
		id, proj, body, aliasesJSON string
	}
	var items []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.proj, &it.body, &it.aliasesJSON); err == nil {
			items = append(items, it)
		}
	}
	_ = rows.Close()

	for _, it := range items {
		var al []string
		_ = json.Unmarshal([]byte(it.aliasesJSON), &al)
		if err := upsertSearchArtifactsTx(ctx, tx, owner, it.id, it.proj, it.body, al, now); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(items), nil
}

// Export returns active owner memory alongside tombstone IDs and backup window disclosure.
func (s *Service) Export(ctx context.Context, owner string) (ExportBundle, error) {
	now := s.store.Clock().NowUnixMS()
	records, err := s.listAllTx(ctx, s.store.Reader(), owner)
	if err != nil {
		return ExportBundle{}, err
	}
	tombRows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT memory_id FROM memory_tombstones WHERE owner = ? ORDER BY tombstoned_utc DESC`,
		owner,
	)
	if err != nil {
		return ExportBundle{}, err
	}
	defer tombRows.Close()
	var tombs []string
	for tombRows.Next() {
		var id string
		if err := tombRows.Scan(&id); err == nil {
			tombs = append(tombs, id)
		}
	}
	return ExportBundle{
		Owner:               owner,
		ExportedUTC:         now,
		ActiveRecords:       records,
		TombstonedIDs:       tombs,
		BackupRetentionNote: "Forgotten items are removed from active memory, FTS5, and embeddings immediately. Offline encrypted backups purge tombstoned entries automatically during restore verification.",
	}, nil
}

func supersedeInTx(ctx context.Context, tx *sql.Tx, owner, oldID, newID string, now int64) (bool, error) {
	res, err := tx.ExecContext(
		ctx,
		`UPDATE memory_versions SET valid_until_utc = ? WHERE owner = ? AND memory_id = ? AND tombstoned_utc IS NULL`,
		now, owner, oldID,
	)
	if err != nil {
		return false, err
	}
	_, _ = tx.ExecContext(
		ctx,
		`UPDATE memory_meta SET superseded_by = ?, updated_utc = ? WHERE owner = ? AND memory_id = ?`,
		newID, now, owner, oldID,
	)
	// Remove old active search artifacts so outdated facts never rank via stale FTS/vectors.
	_, _ = tx.ExecContext(ctx, `DELETE FROM memory_fts WHERE owner = ? AND memory_id = ?`, owner, oldID)
	_, _ = tx.ExecContext(ctx, `DELETE FROM memory_embeddings WHERE owner = ? AND memory_id = ?`, owner, oldID)
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func upsertSearchArtifactsTx(ctx context.Context, tx *sql.Tx, owner, memID, project, body string, aliases []string, now int64) error {
	_, _ = tx.ExecContext(ctx, `DELETE FROM memory_fts WHERE owner = ? AND memory_id = ?`, owner, memID)
	indexedText := body
	if len(aliases) > 0 {
		indexedText = body + " " + strings.Join(aliases, " ")
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO memory_fts(owner, memory_id, project, content_text) VALUES (?, ?, ?, ?)`,
		owner, memID, project, indexedText,
	); err != nil {
		return fmt.Errorf("upsert memory_fts: %w", err)
	}
	vec := ComputeMultilingualVector(indexedText + " " + project)
	vecJSON, _ := json.Marshal(vec)
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO memory_embeddings(owner, memory_id, vector_json, updated_utc) VALUES (?, ?, ?, ?)
		 ON CONFLICT(owner, memory_id) DO UPDATE SET vector_json = excluded.vector_json, updated_utc = excluded.updated_utc`,
		owner, memID, string(vecJSON), now,
	); err != nil {
		return fmt.Errorf("upsert memory_embeddings: %w", err)
	}
	return nil
}

func validRecordType(rt RecordType) bool {
	switch rt {
	case TypeWorking, TypeEpisode, TypeFact, TypeProcedure, TypeCommitment, TypePreference:
		return true
	default:
		return false
	}
}

func validSensitivity(c policy.DataClass) bool {
	switch c {
	case policy.DataPublicTest, policy.DataShared, policy.DataLocalOnly:
		return true
	default:
		return false
	}
}

func touchesProtectedGovernance(rt RecordType, content string) bool {
	if rt == TypePreference {
		return true
	}
	lower := strings.ToLower(content)
	for _, kw := range []string{"identity", "owner name", "permission", "quiet hour", "grant", "allow deploy", "trusted"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func normalizeAliases(in []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, a := range in {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		k := strings.ToLower(a)
		if !seen[k] {
			seen[k] = true
			out = append(out, a)
		}
	}
	return out
}

func readRecordTx(ctx context.Context, tx *sql.Tx, owner, memID string) (MemoryRecord, error) {
	var r MemoryRecord
	var rt, sens, aliasesJSON string
	var validUntil, tomb sql.NullInt64
	var pinned int
	var cand string
	err := tx.QueryRowContext(
		ctx,
		`SELECT mv.owner, mv.memory_id, mv.record_type, mv.project, mm.device_scope, mv.sensitivity,
		        mv.content_text, mv.source_ref, mv.valid_from_utc, mv.valid_until_utc, mv.tombstoned_utc,
		        mv.version, mm.pinned, mm.candidate_status, mm.superseded_by, mm.aliases_json, mm.updated_utc
		 FROM memory_versions mv
		 JOIN memory_meta mm ON mm.owner = mv.owner AND mm.memory_id = mv.memory_id
		 WHERE mv.owner = ? AND mv.memory_id = ?`,
		owner, memID,
	).Scan(
		&r.Owner, &r.MemoryID, &rt, &r.Project, &r.DeviceScope, &sens,
		&r.ContentText, &r.SourceRef, &r.ValidFromUTC, &validUntil, &tomb,
		&r.Version, &pinned, &cand, &r.SupersededBy, &aliasesJSON, &r.UpdatedUTC,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	r.RecordType = RecordType(rt)
	r.Sensitivity = policy.DataClass(sens)
	r.Pinned = pinned == 1
	r.CandidateStatus = CandidateStatus(cand)
	if validUntil.Valid {
		v := validUntil.Int64
		r.ValidUntilUTC = &v
	}
	if tomb.Valid {
		t := tomb.Int64
		r.TombstonedUTC = &t
	}
	_ = json.Unmarshal([]byte(aliasesJSON), &r.Aliases)
	return r, nil
}
