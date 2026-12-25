// Package chat manages cross-device threads, idempotent messages, tombstones,
// cursor-resumable sync events, and consistent snapshots.
package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/devices"
	"github.com/ajay/friday/internal/store"
)

var (
	ErrInvalidMessage   = errors.New("thread_id, client_id, and body or artifact_id are required")
	ErrMessageNotFound  = errors.New("message not found")
	ErrMessageDeleted   = errors.New("message already deleted; stale edit rejected")
	ErrVersionConflict  = errors.New("message version conflict")
)

// PostMessageInput represents a client-persisted message sent with idempotency.
type PostMessageInput struct {
	Owner        string `json:"-"`
	SenderDevice string `json:"-"`
	ThreadID     string `json:"thread_id"`
	ThreadTitle  string `json:"thread_title,omitempty"`
	Project      string `json:"project,omitempty"`
	ClientID     string `json:"client_id"`
	Body         string `json:"body"`
	ArtifactID   string `json:"artifact_id,omitempty"`
}

// MessageRecord is the server-committed chat message view.
type MessageRecord struct {
	MessageID    string `json:"message_id"`
	ThreadID     string `json:"thread_id"`
	ClientID     string `json:"client_id"`
	SenderDevice string `json:"sender_device"`
	Body         string `json:"body"`
	ArtifactID   string `json:"artifact_id,omitempty"`
	Seq          int64  `json:"seq"`
	CreatedUTC   int64  `json:"created_utc"`
	DeletedUTC   int64  `json:"deleted_utc,omitempty"`
	Version      int64  `json:"version"`
	Deduplicated bool   `json:"deduplicated,omitempty"`
	SyncStatus   string `json:"sync_status,omitempty"`
}

// SyncEvent is a cursor-ordered delta item in the cross-device sync stream.
type SyncEvent struct {
	Seq        int64  `json:"seq"`
	Kind       string `json:"kind"`
	EntityID   string `json:"entity_id"`
	ThreadID   string `json:"thread_id,omitempty"`
	Payload    string `json:"payload"`
	CreatedUTC int64  `json:"created_utc"`
}

// DeltaResponse is returned by GET /v1/events?after=.
type DeltaResponse struct {
	After            int64       `json:"after"`
	Cursor           int64       `json:"cursor"`
	SnapshotRequired bool        `json:"snapshot_required"`
	Events           []SyncEvent `json:"events"`
}

// ThreadRecord summarizes a conversation thread.
type ThreadRecord struct {
	ThreadID   string `json:"thread_id"`
	Title      string `json:"title"`
	Project    string `json:"project,omitempty"`
	UpdatedUTC int64  `json:"updated_utc"`
}

// SnapshotResponse returns an atomic authorized snapshot and cursor when deltas expired.
type SnapshotResponse struct {
	Cursor   int64                `json:"cursor"`
	Threads  []ThreadRecord       `json:"threads"`
	Messages []MessageRecord      `json:"messages"`
	Devices  []devices.DeviceView `json:"devices"`
}

// Service implements cross-device chat persistence and sync recovery.
type Service struct {
	store   *store.Store
	devices *devices.Service
}

// NewService constructs a chat Service backed by st.
func NewService(st *store.Store) *Service {
	return &Service{
		store:   st,
		devices: devices.NewService(st),
	}
}

// PostMessage persists a thread message atomically and deduplicates on (owner, thread_id, client_id).
func (s *Service) PostMessage(ctx context.Context, in PostMessageInput) (MessageRecord, error) {
	var zero MessageRecord
	in.ThreadID = strings.TrimSpace(in.ThreadID)
	in.ClientID = strings.TrimSpace(in.ClientID)
	in.Body = strings.TrimSpace(in.Body)
	in.ArtifactID = strings.TrimSpace(in.ArtifactID)
	if in.Owner == "" || in.ThreadID == "" || in.ClientID == "" || (in.Body == "" && in.ArtifactID == "") {
		return zero, ErrInvalidMessage
	}

	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return zero, err
	}
	defer func() { _ = tx.Rollback() }()

	// Idempotency check on (owner, thread_id, client_id).
	var existing MessageRecord
	var art sql.NullString
	var del sql.NullInt64
	err = tx.QueryRowContext(
		ctx,
		`SELECT message_id, thread_id, client_id, sender_device, body_redacted, artifact_id, seq, created_utc, deleted_utc, version
		 FROM messages WHERE owner = ? AND thread_id = ? AND client_id = ?`,
		in.Owner, in.ThreadID, in.ClientID,
	).Scan(&existing.MessageID, &existing.ThreadID, &existing.ClientID, &existing.SenderDevice, &existing.Body, &art, &existing.Seq, &existing.CreatedUTC, &del, &existing.Version)
	if err == nil {
		if art.Valid {
			existing.ArtifactID = art.String
		}
		if del.Valid {
			existing.DeletedUTC = del.Int64
		}
		existing.Deduplicated = true
		existing.SyncStatus = "server_accepted"
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return zero, err
	}

	title := strings.TrimSpace(in.ThreadTitle)
	if title == "" {
		title = in.ThreadID
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO threads(owner, thread_id, title, project, created_utc, updated_utc, version)
		 VALUES (?, ?, ?, ?, ?, ?, 1)
		 ON CONFLICT(owner, thread_id) DO UPDATE SET updated_utc = excluded.updated_utc`,
		in.Owner, in.ThreadID, title, in.Project, now, now,
	); err != nil {
		return zero, fmt.Errorf("upsert thread: %w", err)
	}

	msgID := "MSG-" + uuid.NewString()[:12]
	payloadBytes, _ := json.Marshal(map[string]any{
		"message_id":    msgID,
		"thread_id":     in.ThreadID,
		"client_id":     in.ClientID,
		"sender_device": in.SenderDevice,
		"body":          in.Body,
		"artifact_id":   in.ArtifactID,
		"created_utc":   now,
		"version":       1,
	})
	evRes, err := tx.ExecContext(
		ctx,
		`INSERT INTO sync_events(owner, kind, entity_id, thread_id, payload_json, created_utc)
		 VALUES (?, 'message.created', ?, ?, ?, ?)`,
		in.Owner, msgID, in.ThreadID, string(payloadBytes), now,
	)
	if err != nil {
		return zero, fmt.Errorf("insert sync event: %w", err)
	}
	seq, _ := evRes.LastInsertId()

	var artArg sql.NullString
	if in.ArtifactID != "" {
		artArg = sql.NullString{String: in.ArtifactID, Valid: true}
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO messages(owner, message_id, thread_id, client_id, sender_device, body_redacted, artifact_id, seq, created_utc, deleted_utc, version)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, 1)`,
		in.Owner, msgID, in.ThreadID, in.ClientID, in.SenderDevice, in.Body, artArg, seq, now,
	); err != nil {
		return zero, fmt.Errorf("insert message: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return zero, err
	}
	return MessageRecord{
		MessageID:    msgID,
		ThreadID:     in.ThreadID,
		ClientID:     in.ClientID,
		SenderDevice: in.SenderDevice,
		Body:         in.Body,
		ArtifactID:   in.ArtifactID,
		Seq:          seq,
		CreatedUTC:   now,
		Version:      1,
		Deduplicated: false,
		SyncStatus:   "server_accepted",
	}, nil
}

// EditMessage updates a live message only if it has not been deleted and version matches.
func (s *Service) EditMessage(ctx context.Context, owner, messageID, newBody string, expectedVersion int64) (MessageRecord, error) {
	var zero MessageRecord
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return zero, err
	}
	defer func() { _ = tx.Rollback() }()

	var threadID, clientID, sender string
	var version, createdUTC int64
	var deleted sql.NullInt64
	err = tx.QueryRowContext(
		ctx,
		`SELECT thread_id, client_id, sender_device, version, created_utc, deleted_utc
		 FROM messages WHERE owner = ? AND message_id = ?`,
		owner, messageID,
	).Scan(&threadID, &clientID, &sender, &version, &createdUTC, &deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return zero, ErrMessageNotFound
	}
	if err != nil {
		return zero, err
	}
	if deleted.Valid {
		return zero, ErrMessageDeleted
	}
	if expectedVersion > 0 && version != expectedVersion {
		return zero, ErrVersionConflict
	}

	newVer := version + 1
	payloadBytes, _ := json.Marshal(map[string]any{
		"message_id": messageID,
		"thread_id":  threadID,
		"body":       strings.TrimSpace(newBody),
		"version":    newVer,
	})
	evRes, err := tx.ExecContext(
		ctx,
		`INSERT INTO sync_events(owner, kind, entity_id, thread_id, payload_json, created_utc)
		 VALUES (?, 'message.edited', ?, ?, ?, ?)`,
		owner, messageID, threadID, string(payloadBytes), now,
	)
	if err != nil {
		return zero, err
	}
	seq, _ := evRes.LastInsertId()

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE messages SET body_redacted = ?, seq = ?, version = ? WHERE owner = ? AND message_id = ? AND deleted_utc IS NULL`,
		strings.TrimSpace(newBody), seq, newVer, owner, messageID,
	); err != nil {
		return zero, err
	}
	if err := tx.Commit(); err != nil {
		return zero, err
	}
	return MessageRecord{
		MessageID:    messageID,
		ThreadID:     threadID,
		ClientID:     clientID,
		SenderDevice: sender,
		Body:         strings.TrimSpace(newBody),
		Seq:          seq,
		CreatedUTC:   createdUTC,
		Version:      newVer,
		SyncStatus:   "server_accepted",
	}, nil
}

// DeleteMessage tombstones a message atomically so stale offline edits cannot revive it (P07-02).
func (s *Service) DeleteMessage(ctx context.Context, owner, messageID string) (int64, error) {
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var threadID string
	var version int64
	var deleted sql.NullInt64
	err = tx.QueryRowContext(
		ctx,
		`SELECT thread_id, version, deleted_utc FROM messages WHERE owner = ? AND message_id = ?`,
		owner, messageID,
	).Scan(&threadID, &version, &deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrMessageNotFound
	}
	if err != nil {
		return 0, err
	}
	if deleted.Valid {
		return deleted.Int64, nil
	}

	payloadBytes, _ := json.Marshal(map[string]any{
		"message_id":  messageID,
		"thread_id":   threadID,
		"deleted_utc": now,
	})
	evRes, err := tx.ExecContext(
		ctx,
		`INSERT INTO sync_events(owner, kind, entity_id, thread_id, payload_json, created_utc)
		 VALUES (?, 'message.deleted', ?, ?, ?, ?)`,
		owner, messageID, threadID, string(payloadBytes), now,
	)
	if err != nil {
		return 0, err
	}
	seq, _ := evRes.LastInsertId()

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE messages SET body_redacted = '', deleted_utc = ?, seq = ?, version = version + 1
		 WHERE owner = ? AND message_id = ?`,
		now, seq, owner, messageID,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return seq, nil
}

// CompactBefore sets the retention horizon so stale cursors recover via GET /v1/snapshot.
func (s *Service) CompactBefore(ctx context.Context, owner string, minSeq int64) error {
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO sync_retention(owner, min_available_seq, updated_utc) VALUES (?, ?, ?)
		 ON CONFLICT(owner) DO UPDATE SET min_available_seq = MAX(min_available_seq, excluded.min_available_seq), updated_utc = excluded.updated_utc`,
		owner, minSeq, now,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM sync_events WHERE owner = ? AND seq < ?`,
		owner, minSeq,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// ListSyncEvents returns ordered deltas after `afterSeq`, or `SnapshotRequired: true` if cursor expired.
func (s *Service) ListSyncEvents(ctx context.Context, owner string, afterSeq int64, limit int) (DeltaResponse, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	var res DeltaResponse
	res.After = afterSeq

	var minSeq int64
	_ = s.store.Reader().QueryRowContext(
		ctx,
		`SELECT COALESCE(min_available_seq, 0) FROM sync_retention WHERE owner = ?`,
		owner,
	).Scan(&minSeq)
	if minSeq > 0 && afterSeq < minSeq {
		res.SnapshotRequired = true
		_ = s.store.Reader().QueryRowContext(
			ctx,
			`SELECT COALESCE(MAX(seq), ?) FROM sync_events WHERE owner = ?`,
			minSeq, owner,
		).Scan(&res.Cursor)
		return res, nil
	}

	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT seq, kind, entity_id, thread_id, payload_json, created_utc
		 FROM sync_events WHERE owner = ? AND seq > ? ORDER BY seq ASC LIMIT ?`,
		owner, afterSeq, limit,
	)
	if err != nil {
		return res, err
	}
	defer rows.Close()

	res.Cursor = afterSeq
	for rows.Next() {
		var ev SyncEvent
		if err := rows.Scan(&ev.Seq, &ev.Kind, &ev.EntityID, &ev.ThreadID, &ev.Payload, &ev.CreatedUTC); err != nil {
			return res, err
		}
		res.Events = append(res.Events, ev)
		if ev.Seq > res.Cursor {
			res.Cursor = ev.Seq
		}
	}
	return res, rows.Err()
}

// ListThreadMessages returns the most recent non-deleted turns for threadID in chronological order.
func (s *Service) ListThreadMessages(ctx context.Context, owner, threadID string, limit int) ([]MessageRecord, error) {
	if limit <= 0 {
		limit = 16
	}
	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT message_id, thread_id, client_id, sender_device, body_redacted, COALESCE(artifact_id, ''), seq, created_utc, version
		 FROM messages
		 WHERE owner = ? AND thread_id = ? AND deleted_utc IS NULL
		 ORDER BY seq DESC
		 LIMIT ?`,
		owner, strings.TrimSpace(threadID), limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var rev []MessageRecord
	for rows.Next() {
		var m MessageRecord
		if err := rows.Scan(&m.MessageID, &m.ThreadID, &m.ClientID, &m.SenderDevice, &m.Body, &m.ArtifactID, &m.Seq, &m.CreatedUTC, &m.Version); err != nil {
			return nil, err
		}
		m.SyncStatus = "server_accepted"
		rev = append(rev, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Reverse DESC -> ASC chronological order
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev, nil
}

// GetSnapshot loads a consistent authorized state snapshot and current cursor.
func (s *Service) GetSnapshot(ctx context.Context, owner string) (SnapshotResponse, error) {
	var snap SnapshotResponse
	_ = s.store.Reader().QueryRowContext(
		ctx,
		`SELECT COALESCE(MAX(seq), 0) FROM sync_events WHERE owner = ?`,
		owner,
	).Scan(&snap.Cursor)

	tRows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT thread_id, title, project, updated_utc FROM threads WHERE owner = ? ORDER BY updated_utc DESC`,
		owner,
	)
	if err != nil {
		return snap, err
	}
	defer tRows.Close()
	for tRows.Next() {
		var tr ThreadRecord
		if err := tRows.Scan(&tr.ThreadID, &tr.Title, &tr.Project, &tr.UpdatedUTC); err != nil {
			return snap, err
		}
		snap.Threads = append(snap.Threads, tr)
	}
	if err := tRows.Err(); err != nil {
		return snap, err
	}

	mRows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT message_id, thread_id, client_id, sender_device, body_redacted, COALESCE(artifact_id, ''), seq, created_utc, COALESCE(deleted_utc, 0), version
		 FROM messages WHERE owner = ? ORDER BY seq ASC`,
		owner,
	)
	if err != nil {
		return snap, err
	}
	defer mRows.Close()
	for mRows.Next() {
		var m MessageRecord
		if err := mRows.Scan(&m.MessageID, &m.ThreadID, &m.ClientID, &m.SenderDevice, &m.Body, &m.ArtifactID, &m.Seq, &m.CreatedUTC, &m.DeletedUTC, &m.Version); err != nil {
			return snap, err
		}
		m.SyncStatus = "server_accepted"
		snap.Messages = append(snap.Messages, m)
	}
	if err := mRows.Err(); err != nil {
		return snap, err
	}

	devs, err := s.devices.ListDevices(ctx, owner)
	if err != nil {
		return snap, err
	}
	snap.Devices = devs
	return snap, nil
}
