package tasks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// BrowserTakeoverState captures manual takeover & privacy pause status for a browser task (P09-02).
type BrowserTakeoverState struct {
	Owner             string `json:"owner"`
	TaskID            string `json:"task_id"`
	SessionID         string `json:"session_id"`
	State             string `json:"state"` // "automated", "takeover_paused", "resumed", "stopped"
	OriginURL         string `json:"origin_url,omitempty"`
	SnapshotSuspended bool   `json:"snapshot_suspended"`
	ActionToken       string `json:"action_token,omitempty"`
	Generation        int64  `json:"generation"`
	ExpiresUTC        int64  `json:"expires_utc"`
	UpdatedUTC        int64  `json:"updated_utc"`
}

// PauseForTakeover immediately pauses agent automation, suspends screenshots/snapshots for login fields,
// invalidates old action tokens, and increments session generation (P09-02).
func (s *Service) PauseForTakeover(ctx context.Context, owner, taskID, originURL string) (BrowserTakeoverState, error) {
	return s.transitionTakeover(ctx, owner, taskID, "takeover_paused", originURL, true)
}

// ResumeFromTakeover ends manual input suspension and issues a fresh short-lived action token & generation.
func (s *Service) ResumeFromTakeover(ctx context.Context, owner, taskID, originURL string) (BrowserTakeoverState, error) {
	return s.transitionTakeover(ctx, owner, taskID, "resumed", originURL, false)
}

// StopTakeoverSession immediately stops the live browser session and clears pending action tokens.
func (s *Service) StopTakeoverSession(ctx context.Context, owner, taskID string) (BrowserTakeoverState, error) {
	st, err := s.transitionTakeover(ctx, owner, taskID, "stopped", "", true)
	if err != nil {
		return st, err
	}
	_, _ = s.CancelTask(ctx, owner, taskID, "owner_takeover_stop")
	return st, nil
}

// GetTakeoverState returns the current browser session takeover state for taskID.
func (s *Service) GetTakeoverState(ctx context.Context, owner, taskID string) (BrowserTakeoverState, error) {
	var st BrowserTakeoverState
	var susp int
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT owner, task_id, session_id, state, origin_url, snapshot_suspended, action_token, generation, expires_utc, updated_utc
		 FROM browser_takeover_sessions WHERE owner = ? AND task_id = ?`,
		owner, taskID,
	).Scan(&st.Owner, &st.TaskID, &st.SessionID, &st.State, &st.OriginURL, &susp, &st.ActionToken, &st.Generation, &st.ExpiresUTC, &st.UpdatedUTC)
	if errors.Is(err, sql.ErrNoRows) {
		return BrowserTakeoverState{}, ErrTaskNotFound
	}
	if err != nil {
		return BrowserTakeoverState{}, err
	}
	st.SnapshotSuspended = susp == 1
	return st, nil
}

func (s *Service) transitionTakeover(ctx context.Context, owner, taskID, targetState, originURL string, suspendSnapshots bool) (BrowserTakeoverState, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(taskID) == "" {
		return BrowserTakeoverState{}, ErrInvalidRequest
	}
	now := s.nowMS()
	exp := now + 15*60*1000
	suspInt := 0
	if suspendSnapshots {
		suspInt = 1
	}

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return BrowserTakeoverState{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM tasks WHERE owner = ? AND task = ?`, owner, taskID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return BrowserTakeoverState{}, ErrTaskNotFound
	} else if err != nil {
		return BrowserTakeoverState{}, err
	}

	var curGen int64
	var sessID, prevOrigin string
	err = tx.QueryRowContext(
		ctx,
		`SELECT session_id, generation, origin_url FROM browser_takeover_sessions WHERE owner = ? AND task_id = ?`,
		owner, taskID,
	).Scan(&sessID, &curGen, &prevOrigin)
	if errors.Is(err, sql.ErrNoRows) {
		sessID = "BR-" + uuid.NewString()[:12]
		curGen = 0
	} else if err != nil {
		return BrowserTakeoverState{}, err
	}

	nextGen := curGen + 1
	if originURL == "" {
		originURL = prevOrigin
	}
	actionTok := ""
	if targetState == "resumed" || targetState == "automated" {
		actionTok = fmt.Sprintf("act-g%d-%s", nextGen, uuid.NewString()[:8])
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO browser_takeover_sessions(owner, task_id, session_id, state, origin_url, snapshot_suspended, action_token, generation, expires_utc, updated_utc)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(owner, task_id) DO UPDATE SET
		     state = excluded.state,
		     origin_url = excluded.origin_url,
		     snapshot_suspended = excluded.snapshot_suspended,
		     action_token = excluded.action_token,
		     generation = excluded.generation,
		     expires_utc = excluded.expires_utc,
		     updated_utc = excluded.updated_utc`,
		owner, taskID, sessID, targetState, originURL, suspInt, actionTok, nextGen, exp, now,
	); err != nil {
		return BrowserTakeoverState{}, err
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO events(owner, task, kind, sent, payload_json, created_utc)
		 VALUES (?, ?, 'browser.takeover', 0, ?, ?)`,
		owner, taskID,
		fmt.Sprintf(`{"state":%q,"generation":%d,"snapshot_suspended":%v}`, targetState, nextGen, suspendSnapshots),
		now,
	); err != nil {
		return BrowserTakeoverState{}, err
	}

	if err := tx.Commit(); err != nil {
		return BrowserTakeoverState{}, err
	}
	return BrowserTakeoverState{
		Owner:             owner,
		TaskID:            taskID,
		SessionID:         sessID,
		State:             targetState,
		OriginURL:         originURL,
		SnapshotSuspended: suspendSnapshots,
		ActionToken:       actionTok,
		Generation:        nextGen,
		ExpiresUTC:        exp,
		UpdatedUTC:        now,
	}, nil
}
