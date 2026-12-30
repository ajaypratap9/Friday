package tasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type LivePlan struct {
	Thread, Goal string
	Private      bool
}

type Checkpoint struct {
	Worker     string `json:"worker"`
	Generation int64  `json:"generation"`
	Op         string `json:"op"`
	Index      int    `json:"index"`
	Action     string `json:"action"`
	Evidence   string `json:"evidence"`
	Receipt    string `json:"receipt"`
}
type Progress struct {
	RepeatWidth int      `json:"repeat_width,omitempty"`
	Cursor      int      `json:"cursor"`
	Calls       int      `json:"calls"`
	Pending     string   `json:"pending,omitempty"`
	Generation  int64    `json:"generation"`
	History     []string `json:"history,omitempty"`
	State       string   `json:"state"`
	Reason      string   `json:"reason,omitempty"`
}

func insertLiveTx(ctx context.Context, tx *sql.Tx, in CreateTaskInput, id string, now int64) error {
	p := in.Live
	if p.Thread == "" || p.Goal == "" {
		return ErrInvalidRequest
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO live_runs(owner,task,thread,private) VALUES(?,?,?,?)", in.Owner, id, p.Thread, p.Private); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO work_graphs(owner,graph_id,goal,status,step_budget_default,deadline_utc,cost_limit_cents,created_utc,updated_utc)
 VALUES(?,?,?,'planned',128,?,64,?,?)`, in.Owner, id, p.Goal, now+900000, now, now); err != nil {
		return err
	}
	role := "browser"
	if strings.HasPrefix(in.Operation, "desktop.") {
		role = "vision"
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO work_nodes(owner,graph_id,node_id,role,step_index,output_type,expected_revision,status,updated_utc)
 VALUES(?,?,'execute',?,1,'proof',?,'pending',?)`, in.Owner, id, role, in.InputRevision, now)
	return err
}
func (s *Service) IsLive(ctx context.Context, owner, id string) (bool, error) {
	var live bool
	err := s.store.Reader().QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM live_runs WHERE owner=? AND task=?)", owner, id).Scan(&live)
	return live, err
}

// Checkpoint fences each intent before the worker touches the UI. A lost
// acknowledgement leaves a pending effect for review, never a blind replay.
func (s *Service) Checkpoint(ctx context.Context, owner, id string, c Checkpoint) (Progress, error) {
	return s.advance(ctx, owner, id, c, false)
}
func (s *Service) ResumeLive(ctx context.Context, owner, id string, c Checkpoint) (Progress, error) {
	return s.advance(ctx, owner, id, c, true)
}
func (s *Service) advance(ctx context.Context, owner, id string, c Checkpoint, resume bool) (Progress, error) {
	var p Progress
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	now := s.nowMS()
	var raw, state, worker, graph string
	var until, expiry, gen, deadline int64
	var limit, budget int
	err = tx.QueryRowContext(ctx, `SELECT l.progress_json,t.state,t.expires,COALESCE(s.worker,''),s.generation,COALESCE(s.lease_until,0),
 g.status,g.deadline_utc,g.step_budget_default,g.cost_limit_cents
 FROM live_runs l JOIN tasks t USING(owner,task) JOIN steps s USING(owner,task) JOIN work_graphs g ON g.owner=t.owner AND g.graph_id=t.task
 WHERE t.owner=? AND t.task=? AND s.receipt IS NULL`, owner, id).Scan(&raw, &state, &expiry, &worker, &gen, &until, &graph, &deadline, &limit, &budget)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrStaleLease
	}
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal([]byte(raw), &p); err != nil {
		return p, err
	}
	if now >= expiry || gen != c.Generation || graph == "cancelled" || graph == "disabled" || graph == "expired" {
		return p, ErrStaleLease
	}
	c.Evidence = strings.TrimSpace(c.Evidence)
	if len(c.Action) > 96 || len(c.Evidence) > 2048 || len(c.Receipt) > 6000 {
		return p, ErrInvalidRequest
	}
	step, node := "running", "running"
	var receipt any
	p.State, p.Reason = "running", ""
	graph = "running"
	report := ""
	untilNext := now + 120000
	record := func() {
		p.Cursor++
		p.History = append(p.History, fmt.Sprintf("%d. %s %s", p.Cursor, p.Pending, c.Evidence))
		if len(p.History) > 128 {
			p.History = p.History[1:]
		}
		p.Pending = ""
	}
	if resume {
		if state != "waiting_approval" && state != "uncertain" || p.Cursor != c.Index {
			return p, ErrInvalidReconciliation
		}
		if p.Pending != "" {
			switch c.Op {
			case "applied":
				if c.Evidence == "" {
					return p, ErrInvalidReconciliation
				}
				record()
			case "not_applied":
				p.Pending = ""
			default:
				return p, ErrInvalidReconciliation
			}
		} else if c.Op != "resume" {
			return p, ErrInvalidReconciliation
		}
		p.State, step, node, graph = "queued", "queued", "pending", "planned"
		deadline, limit, budget = now+900000, p.Cursor+128, p.Calls+64
		untilNext = 0
	} else {
		if state != "running" || until <= now || worker == "" || worker != c.Worker {
			return p, ErrStaleLease
		}
		if c.Op == "begin" || c.Op == "think" || c.Op == "measure" || c.Op == "succeeded" {
			var paused bool
			if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM browser_takeover_sessions WHERE owner=? AND task_id=? AND state IN ('takeover_paused','stopped'))", owner, id).Scan(&paused); err != nil {
				return p, err
			}
			if paused {
				return p, ErrStaleLease
			}
		}
		switch {
		case p.Pending != "" && (p.Generation != gen || c.Op == "failed" || c.Op == "pause"):
			p.State, p.Reason, step, node, graph = "uncertain", "REVIEW_EFFECT", "uncertain", "blocked_evidence", "blocked_review"
		case p.Pending != "" && c.Op != "commit":
			return p, ErrInvalidReconciliation
		case c.Op == "commit":
			if p.Pending == "" || c.Index != p.Cursor+1 || c.Action != p.Pending {
				return p, ErrInvalidReconciliation
			}
			record()
		case c.Op == "succeeded" || c.Op == "failed":
			if c.Op == "succeeded" {
				switch strings.Trim(strings.ToLower(c.Evidence), ".! ") {
				case "loaded", "opened", "page loaded", "done", "success":
					return p, ErrInvalidRequest
				}
				var missing bool
				if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM work_nodes WHERE owner=? AND graph_id=? AND node_id!='execute' AND status!='verified')", owner, id).Scan(&missing); err != nil {
					return p, err
				}
				if missing {
					return p, ErrInvalidRequest
				}
			}
			if c.Op == "succeeded" && (p.RepeatWidth != 0 || len(c.Evidence) < 3 || strings.TrimSpace(c.Receipt) == "") {
				return p, ErrInvalidRequest
			}
			p.State, step, receipt = c.Op, c.Op, c.Receipt
			node, graph = "verified", "completed"
			if c.Op == "failed" {
				node, graph, p.Reason = "failed", "blocked_review", c.Receipt
			}
			report = c.Receipt
		case c.Op == "pause":
			switch c.Action {
			case "MISSING_SCREENSHOT", "NO_MODEL", "NO_PERMISSION", "PRIVATE_LOGIN", "STALE_SELECTION", "NEEDS_INPUT", "NO_WORKER":
			default:
				return p, ErrInvalidRequest
			}
			p.State, p.Reason, node, graph = "waiting_approval", c.Action, "blocked_evidence", "blocked_review"
		case now >= deadline || p.Cursor >= limit || c.Op == "think" && p.Calls >= budget:
			p.State, p.Reason, node, graph = "waiting_approval", "BUDGET", "blocked_evidence", "paused_budget"
		case c.Op == "measure":
			var m struct {
				WidthPx, InnerWidth, ScrollWidth, OverflowPx int
				Artifact                                     string
			}
			if c.Index != p.Cursor+1 || c.Action != "viewport" || json.Unmarshal([]byte(c.Evidence), &m) != nil || m.WidthPx < 240 || m.WidthPx > 3840 || m.WidthPx != m.InnerWidth || m.ScrollWidth <= 0 || m.OverflowPx != max(0, m.ScrollWidth-m.InnerWidth) {
				return p, ErrInvalidRequest
			}
			// Each viewport has one current graph node. Events keep prior revisions.
			status := "verified"
			if m.OverflowPx > 0 {
				var uploaded bool
				if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM artifacts a JOIN artifact_blobs b USING(owner,artifact_id)
 WHERE a.owner=? AND a.task=? AND a.artifact_id=? AND a.mime_type='image/jpeg' AND a.size_bytes>0 AND b.completed_utc IS NOT NULL AND a.expires_utc>?)`, owner, id, m.Artifact, now).Scan(&uploaded); err != nil {
					return p, err
				}
				if !uploaded {
					status = "blocked_evidence"
				}
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO work_nodes(owner,graph_id,node_id,parent_node_id,depth,role,step_index,output_type,status,evidence_ref,updated_utc)
 VALUES(?,?,?,'execute',1,'browser',?,'viewport',?,?,?)
 ON CONFLICT(owner,graph_id,node_id) DO UPDATE SET evidence_ref=excluded.evidence_ref,status=excluded.status,retry_count=work_nodes.retry_count+1,updated_utc=excluded.updated_utc`,
				owner, id, fmt.Sprintf("width-%d", m.WidthPx), c.Index+1, status, c.Evidence, now); err != nil {
				return p, err
			}
			if p.RepeatWidth == m.WidthPx {
				p.RepeatWidth = 0
			}
			p.Pending = c.Action
			record()
		case c.Op == "think":
			// Reserve one estimated cent per inference. This is a planning allowance.
			p.Calls++
		case c.Op == "begin":
			if c.Index != p.Cursor+1 || c.Action == "" {
				return p, ErrInvalidRequest
			}
			p.Pending = c.Action
		case c.Op != "read":
			return p, ErrInvalidRequest
		}
		p.Generation = gen
		if p.State == "waiting_approval" || p.State == "uncertain" {
			report = p.Reason
			if c.Action == "MISSING_SCREENSHOT" {
				report += "\n" + c.Receipt
			}
			untilNext = 0
		}
	}
	data, _ := json.Marshal(p)
	queries := []struct {
		q    string
		args []any
	}{
		{"UPDATE live_runs SET progress_json=?,report=? WHERE owner=? AND task=?", []any{string(data), report}},
		{"UPDATE tasks SET state=?,reason=?,updated_utc=?,version=version+1 WHERE owner=? AND task=?", []any{p.State, p.Reason, now}},
		{"UPDATE steps SET step_state=?,receipt=?,lease_until=?,updated_utc=? WHERE owner=? AND task=?", []any{step, receipt, untilNext, now}},
		{"UPDATE work_graphs SET status=?,spent_cents=?,total_requests=?,cost_limit_cents=?,step_budget_default=?,deadline_utc=?,updated_utc=? WHERE owner=? AND graph_id=?", []any{graph, p.Calls, p.Calls, budget, limit, deadline, now}},
		{"UPDATE work_nodes SET status=?,evidence_ref=CASE WHEN ?='' THEN evidence_ref ELSE ? END,failure_reason=?,retry_count=?,updated_utc=? WHERE owner=? AND graph_id=? AND node_id='execute'", []any{node, c.Evidence, c.Evidence, p.Reason, gen - 1, now}},
	}
	for _, q := range queries {
		if _, err = tx.ExecContext(ctx, q.q, append(q.args, owner, id)...); err != nil {
			return p, err
		}
	}
	if c.Op != "read" || state != p.State {
		event, _ := json.Marshal(map[string]any{"cursor": p.Cursor, "state": p.State, "reason": p.Reason, "generation": gen, "action": c.Action, "evidence": c.Evidence})
		if _, err = tx.ExecContext(ctx, "INSERT INTO events(owner,task,kind,sent,payload_json,created_utc) VALUES(?,?,?,0,?,?)", owner, id, "live."+c.Op, string(event), now); err != nil {
			return p, err
		}
	}
	return p, tx.Commit()
}

// LiveQueue is also the delivery outbox. A deterministic chat client ID
// makes retries safe if the process stops after posting and before ack.
type LiveItem struct {
	Owner, ID, Thread, State, Report, Operation, Target, Payload string
	Generation                                                   int64
}

func (s *Service) LiveQueue(ctx context.Context) ([]LiveItem, error) {
	now := s.nowMS()
	rows, err := s.store.Reader().QueryContext(ctx, `SELECT l.owner,l.task,l.thread,t.state,l.report,t.operation,t.target,t.payload_json,s.generation
 FROM live_runs l JOIN tasks t USING(owner,task) JOIN steps s USING(owner,task)
 WHERE (l.report!='' AND l.private=0 AND t.state IN ('succeeded','failed','uncertain','waiting_approval')) OR (t.expires>? AND (t.state='queued' OR (t.state='running' AND s.lease_until<=?)) AND s.receipt IS NULL)
 ORDER BY t.updated_utc LIMIT 100`, now, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LiveItem
	for rows.Next() {
		var a LiveItem
		if err = rows.Scan(&a.Owner, &a.ID, &a.Thread, &a.State, &a.Report, &a.Operation, &a.Target, &a.Payload, &a.Generation); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
func (s *Service) AckReport(ctx context.Context, a LiveItem) error {
	_, err := s.store.Writer().ExecContext(ctx, "UPDATE live_runs SET report='' WHERE owner=? AND task=? AND report=? AND EXISTS(SELECT 1 FROM steps WHERE owner=? AND task=? AND generation=?)", a.Owner, a.ID, a.Report, a.Owner, a.ID, a.Generation)
	return err
}

// RepeatWidth binds a revision to one unfinished task in the original project
// and conversation. Ambiguous requests do not create a new task.
func (s *Service) RepeatWidth(ctx context.Context, owner, thread, project, key string, width int, device, token string) (string, error) {
	tx, e := s.store.Writer().BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	var id, raw string
	var prev int
	e = tx.QueryRowContext(ctx, `SELECT r.task,r.width FROM live_revisions r JOIN live_runs l USING(owner,task) JOIN tasks t USING(owner,task)
 WHERE r.owner=? AND r.request_key=? AND l.thread=? AND t.project=?`, owner, key, thread, project).Scan(&id, &prev)
	if e == nil {
		if prev != width {
			return "", ErrIdempotencyConflict
		}
		return id, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return "", e
	}
	var selected string
	if token != "" {
		e = tx.QueryRowContext(ctx, `SELECT json_extract(snapshot,'$.selected') FROM desk_references
 WHERE owner=? AND thread=? AND project=? AND device=? AND name='' AND expires>? AND json_extract(snapshot,'$.token')=?`, owner, thread, project, device, s.nowMS(), token).Scan(&selected)
		if e != nil || selected == "" {
			return "", ErrInvalidRequest
		}
	}
	rows, e := tx.QueryContext(ctx, `SELECT t.task,l.progress_json FROM live_runs l JOIN tasks t USING(owner,task)
 WHERE t.owner=? AND l.thread=? AND t.project=? AND l.private=0 AND t.operation LIKE 'browser.%' AND (?='' OR t.task=?)
 AND t.state IN ('queued','running','waiting_approval') AND t.expires>? AND (t.state!='waiting_approval' OR t.reason='MISSING_SCREENSHOT')
 AND EXISTS(SELECT 1 FROM events e WHERE e.owner=t.owner AND e.task=t.task AND e.kind='live.measure' AND json_extract(json_extract(e.payload_json,'$.evidence'),'$.widthPx')=?) LIMIT 2`, owner, thread, project, selected, selected, s.nowMS(), width)
	if e != nil {
		return "", e
	}
	defer rows.Close()
	if !rows.Next() {
		return "", ErrTaskNotFound
	}
	if e = rows.Scan(&id, &raw); e != nil {
		return "", e
	}
	if rows.Next() {
		return "", ErrInvalidRequest
	}
	if e = rows.Err(); e != nil {
		return "", e
	}
	rows.Close()
	var p Progress
	if e = json.Unmarshal([]byte(raw), &p); e != nil {
		return "", e
	}
	if p.RepeatWidth != 0 || p.Pending != "" {
		return "", ErrInvalidRequest
	}
	p.RepeatWidth = width
	data, _ := json.Marshal(p)
	if _, e = tx.ExecContext(ctx, "INSERT INTO live_revisions(owner,request_key,task,width) VALUES(?,?,?,?)", owner, key, id, width); e != nil {
		return "", e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE live_runs SET progress_json=?,report='' WHERE owner=? AND task=?", string(data), owner, id); e != nil {
		return "", e
	}
	if p.Reason == "MISSING_SCREENSHOT" {
		if _, e = tx.ExecContext(ctx, "UPDATE tasks SET state='queued',reason='' WHERE owner=? AND task=?", owner, id); e != nil {
			return "", e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE steps SET step_state='queued' WHERE owner=? AND task=?", owner, id); e != nil {
			return "", e
		}
	}
	return id, tx.Commit()
}
