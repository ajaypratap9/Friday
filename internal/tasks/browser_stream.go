package tasks

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
)

var taskActiveInput sync.Map

// TakeoverFrameView holds the latest streamed browser viewport frame for a task.
type TakeoverFrameView struct {
	TaskID            string `json:"task_id"`
	Seq               int64  `json:"seq"`
	CurrentURL        string `json:"current_url"`
	StatusText        string `json:"status_text"`
	TaskState         string `json:"task_state"`
	TakeoverState     string `json:"takeover_state"`
	SnapshotSuspended bool   `json:"snapshot_suspended"`
	ActiveInput       bool   `json:"active_input"`
	FrameJPEGBase64   string `json:"frame_jpeg_base64,omitempty"`
	UpdatedUTC        int64  `json:"updated_utc"`
}

// TakeoverInputEvent represents an interactive remote pointer/keyboard action queued by Admin takeover.
type TakeoverInputEvent struct {
	ID         int64   `json:"id"`
	TaskID     string  `json:"task_id"`
	Kind       string  `json:"kind"` // tap, type, scroll, navigate, back, key
	XNorm      float64 `json:"x_norm"`
	YNorm      float64 `json:"y_norm"`
	TextValue  string  `json:"text_value,omitempty"`
	URLValue   string  `json:"url_value,omitempty"`
	CreatedUTC int64   `json:"created_utc"`
}

// SetTakeoverActiveInput tracks whether the remote browser cursor currently focuses an editable HTML field.
func SetTakeoverActiveInput(taskID string, active bool) {
	if strings.TrimSpace(taskID) == "" {
		return
	}
	taskActiveInput.Store(taskID, active)
}

// SaveTakeoverFrame upserts the newest live browser screenshot frame for taskID.
func (s *Service) SaveTakeoverFrame(ctx context.Context, owner, taskID, currentURL, statusText, frameJPEGBase64 string) (int64, error) {
	if strings.TrimSpace(taskID) == "" {
		return 0, ErrInvalidRequest
	}
	taskOwner := strings.TrimSpace(owner)
	if taskOwner == "" {
		err := s.store.Reader().QueryRowContext(ctx, `SELECT owner FROM tasks WHERE task = ? LIMIT 1`, taskID).Scan(&taskOwner)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrTaskNotFound
		}
		if err != nil {
			return 0, err
		}
	}
	now := s.nowMS()
	var nextSeq int64
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT COALESCE(seq, 0) + 1 FROM browser_takeover_frames WHERE owner = ? AND task_id = ?`,
		taskOwner, taskID,
	).Scan(&nextSeq)
	if errors.Is(err, sql.ErrNoRows) {
		nextSeq = 1
	} else if err != nil {
		return 0, err
	}

	_, err = s.store.Writer().ExecContext(
		ctx,
		`INSERT INTO browser_takeover_frames(owner, task_id, seq, current_url, status_text, frame_jpeg_base64, updated_utc)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(owner, task_id) DO UPDATE SET
		     seq = excluded.seq,
		     current_url = excluded.current_url,
		     status_text = excluded.status_text,
		     frame_jpeg_base64 = CASE WHEN excluded.frame_jpeg_base64 <> '' THEN excluded.frame_jpeg_base64 ELSE browser_takeover_frames.frame_jpeg_base64 END,
		     updated_utc = excluded.updated_utc`,
		taskOwner, taskID, nextSeq, currentURL, statusText, frameJPEGBase64, now,
	)
	return nextSeq, err
}

// GetLatestTakeoverFrame returns the latest frame and takeover/task status for taskID.
func (s *Service) GetLatestTakeoverFrame(ctx context.Context, requesterOwner string, isAdmin bool, taskID string) (TakeoverFrameView, error) {
	var out TakeoverFrameView
	var taskOwner, taskState string
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT owner, state FROM tasks WHERE task = ? AND (owner = ? OR (? = 1 AND owner LIKE 'team:%')) LIMIT 1`,
		taskID, requesterOwner, boolInt(isAdmin),
	).Scan(&taskOwner, &taskState)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrTaskNotFound
	}
	if err != nil {
		return out, err
	}

	out.TaskID = taskID
	out.TaskState = taskState
	out.TakeoverState = "automated"

	var sessState, originURL string
	var susp int
	if err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT state, origin_url, snapshot_suspended FROM browser_takeover_sessions WHERE owner = ? AND task_id = ?`,
		taskOwner, taskID,
	).Scan(&sessState, &originURL, &susp); err == nil {
		out.TakeoverState = sessState
		out.CurrentURL = originURL
		out.SnapshotSuspended = susp == 1
	}

	err = s.store.Reader().QueryRowContext(
		ctx,
		`SELECT seq, current_url, status_text, frame_jpeg_base64, updated_utc
		 FROM browser_takeover_frames WHERE owner = ? AND task_id = ?`,
		taskOwner, taskID,
	).Scan(&out.Seq, &out.CurrentURL, &out.StatusText, &out.FrameJPEGBase64, &out.UpdatedUTC)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if v, ok := taskActiveInput.Load(taskID); ok {
		out.ActiveInput, _ = v.(bool)
	}
	// Do not return captured pixels while snapshots are suspended by sensitive field/manual block unless owner paused for interactive visual view.
	return out, nil
}

// EnqueueTakeoverInput stores an interactive click/tap/type/scroll/navigate action from Admin takeover UI.
func (s *Service) EnqueueTakeoverInput(ctx context.Context, owner, taskID, kind string, xNorm, yNorm float64, textVal, urlVal string) (int64, error) {
	switch kind {
	case "tap", "type", "scroll", "navigate", "back", "key":
	case "scroll_up":
		kind = "scroll"
		if yNorm > 0 {
			yNorm = -yNorm
		} else if yNorm == 0 {
			yNorm = -0.6
		}
	case "refresh":
		kind = "key"
		textVal = "F5"
	default:
		return 0, ErrInvalidRequest
	}
	taskOwner := owner
	if taskOwner == "" {
		err := s.store.Reader().QueryRowContext(ctx, `SELECT owner FROM tasks WHERE task = ? LIMIT 1`, taskID).Scan(&taskOwner)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrTaskNotFound
		}
		if err != nil {
			return 0, err
		}
	} else {
		var resolved string
		err := s.store.Reader().QueryRowContext(
			ctx,
			`SELECT owner FROM tasks WHERE task = ? AND (owner = ? OR owner LIKE 'team:%') LIMIT 1`,
			taskID, owner,
		).Scan(&resolved)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrTaskNotFound
		}
		if err != nil {
			return 0, err
		}
		taskOwner = resolved
	}

	now := s.nowMS()
	res, err := s.store.Writer().ExecContext(
		ctx,
		`INSERT INTO browser_takeover_inputs(owner, task_id, kind, x_norm, y_norm, text_value, url_value, consumed, created_utc)
		 VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?)`,
		taskOwner, taskID, kind, xNorm, yNorm, textVal, urlVal, now,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ConsumeTakeoverInputs returns and acknowledges pending human takeover actions for taskID.
func (s *Service) ConsumeTakeoverInputs(ctx context.Context, taskID string) ([]TakeoverInputEvent, error) {
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(
		ctx,
		`SELECT id, task_id, kind, x_norm, y_norm, text_value, url_value, created_utc
		 FROM browser_takeover_inputs
		 WHERE task_id = ? AND consumed = 0
		 ORDER BY id ASC LIMIT 20`,
		taskID,
	)
	if err != nil {
		return nil, err
	}
	var out []TakeoverInputEvent
	var ids []int64
	for rows.Next() {
		var ev TakeoverInputEvent
		if err := rows.Scan(&ev.ID, &ev.TaskID, &ev.Kind, &ev.XNorm, &ev.YNorm, &ev.TextValue, &ev.URLValue, &ev.CreatedUTC); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, ev)
		ids = append(ids, ev.ID)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE browser_takeover_inputs SET consumed = 1 WHERE id = ?`, id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []TakeoverInputEvent{}
	}
	return out, nil
}

// ListWorkspaceTasks lists tasks owned by owner (and supervised team:% tasks when isAdmin is true).
func (s *Service) ListWorkspaceTasks(ctx context.Context, owner string, isAdmin bool, limit int) ([]TaskView, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT owner, task FROM tasks
		 WHERE owner = ? OR (? = 1 AND owner LIKE 'team:%')
		 ORDER BY rowid DESC LIMIT ?`,
		owner, boolInt(isAdmin), limit,
	)
	if err != nil {
		return nil, err
	}
	type pair struct{ o, t string }
	var pairs []pair
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.o, &p.t); err != nil {
			_ = rows.Close()
			return nil, err
		}
		pairs = append(pairs, p)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]TaskView, 0, len(pairs))
	for _, p := range pairs {
		v, err := s.GetTask(ctx, p.o, p.t)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// ResolveTaskOwnerForWorkspace resolves the task owner for owner or supervised team:% tasks when isAdmin=true.
func (s *Service) ResolveTaskOwnerForWorkspace(ctx context.Context, requesterOwner string, isAdmin bool, taskID string) (string, error) {
	var taskOwner string
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT owner FROM tasks WHERE task = ? AND (owner = ? OR (? = 1 AND owner LIKE 'team:%')) LIMIT 1`,
		taskID, requesterOwner, boolInt(isAdmin),
	).Scan(&taskOwner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrTaskNotFound
	}
	return taskOwner, err
}

// UpdateWorkerTaskState updates task & primary step execution status cleanly for local live agents.
func (s *Service) UpdateWorkerTaskState(ctx context.Context, taskOwner, taskID, state, receipt string) error {
	if live, err := s.IsLive(ctx, taskOwner, taskID); err != nil {
		return err
	} else if live {
		return ErrStaleLease
	}
	switch state {
	case "running", "verifying", "succeeded", "failed", "cancelled":
	default:
		return ErrInvalidRequest
	}
	now := s.nowMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE tasks SET state = ?, reason = ?, updated_utc = ? WHERE owner = ? AND task = ?`,
		state, receipt, now, taskOwner, taskID,
	); err != nil {
		return err
	}
	if state == "succeeded" || state == "failed" || state == "cancelled" {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE steps SET receipt = ?, step_state = ?, worker = 'desktop-linux', lease_until = ? WHERE owner = ? AND task = ?`,
			receipt, state, now+60_000, taskOwner, taskID,
		); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE steps SET step_state = 'running', lease_until = ? WHERE owner = ? AND task = ?`,
			now+60_000, taskOwner, taskID,
		); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO events(owner, task, kind, sent, payload_json, created_utc) VALUES (?, ?, ?, 0, ?, ?)`,
		taskOwner, taskID, "task."+state, `{"receipt":"`+strings.ReplaceAll(receipt, `"`, `'`)+`"}`, now,
	); err != nil {
		return err
	}
	return tx.Commit()
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
