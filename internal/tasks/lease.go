// Package tasks implements durable idempotent task creation, step leasing with generation fencing,
// receipt reconciliation, and cancellation for the FRIDAY coordinator.
package tasks

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/store"
)

const (
	// DefaultLeaseSeconds is the step lease duration (60s) specified in architecture.md & phase2.md.
	DefaultLeaseSeconds = 60
	// DefaultRenewSeconds is the worker renewal cadence (20s) specified in architecture.md & phase2.md.
	DefaultRenewSeconds = 20
	// DefaultTTLSeconds is the default task expiry window.
	DefaultTTLSeconds = 900
)

var (
	ErrInvalidRequest        = errors.New("invalid task request")
	ErrIdempotencyConflict   = errors.New("idempotency key reused with different payload")
	ErrStorageFull           = errors.New("storage budget exceeded; refusing new write")
	ErrTaskNotFound          = errors.New("task not found")
	ErrNoRunnableStep        = errors.New("no runnable step available")
	ErrStaleLease            = errors.New("stale generation, expired lease, or mismatched worker")
	ErrInvalidReconciliation = errors.New("step is not in uncertain state")
)

// AllowedOperations defines the typed Phase 2-9 operation allowlist.
var AllowedOperations = map[string]bool{
	"project.preview":       true,
	"workspace.open_sample": true,
	"fixture.echo":          true,
	"task.noop":             true,
	"browser.layout_check":  true,
	"browser.session":       true,
	"browser.agent":         true,
	"browser.search":        true,
	"browser.vision_agent":  true,
	"desktop.brave_youtube": true,
	"desktop.action":        true,
	"desktop.vision_agent":  true,
}

// CreateTaskInput defines a validated typed goal submitted by an owner device.
type CreateTaskInput struct {
	Live          *LivePlan       `json:"-"`
	Owner         string          `json:"-"`
	RequestKey    string          `json:"-"`
	Operation     string          `json:"operation"`
	Target        string          `json:"target"`
	Project       string          `json:"project,omitempty"`
	InputRevision string          `json:"revision"`
	Payload       json.RawMessage `json:"payload,omitempty"`
	TTLSeconds    int64           `json:"ttl_seconds,omitempty"`
	StepName      string          `json:"step_name,omitempty"`
	InitialState  string          `json:"-"`
	InitialReason string          `json:"-"`
}

// CreateTaskResult reports the persisted durable task state.
type CreateTaskResult struct {
	TaskID       string `json:"task_id"`
	State        string `json:"state"`
	Seq          int64  `json:"seq"`
	Deduplicated bool   `json:"deduplicated"`
	Reason       string `json:"reason,omitempty"`
}

// TaskView summarizes a task, its steps, and its committed events for an authenticated owner.
type TaskView struct {
	TaskID        string      `json:"task_id"`
	Operation     string      `json:"operation"`
	Target        string      `json:"target"`
	Project       string      `json:"project,omitempty"`
	InputRevision string      `json:"revision"`
	State         string      `json:"state"`
	Expires       int64       `json:"expires"`
	Reason        string      `json:"reason,omitempty"`
	CreatedUTC    int64       `json:"created_utc"`
	UpdatedUTC    int64       `json:"updated_utc"`
	Steps         []StepView  `json:"steps"`
	Events        []EventView `json:"events"`
}

// StepView exposes current lease generation and verification outcome.
type StepView struct {
	Step         string `json:"step"`
	State        string `json:"state"`
	Generation   int64  `json:"generation"`
	Worker       string `json:"worker,omitempty"`
	LeaseUntil   int64  `json:"lease_until,omitempty"`
	OperationKey string `json:"operation_key"`
	Receipt      string `json:"receipt,omitempty"`
	OutcomeJSON  string `json:"outcome_json,omitempty"`
}

// EventView represents an ordered event delta for cursor sync.
type EventView struct {
	Seq        int64  `json:"seq"`
	TaskID     string `json:"task_id"`
	Kind       string `json:"kind"`
	Sent       bool   `json:"sent"`
	Payload    string `json:"payload"`
	CreatedUTC int64  `json:"created_utc"`
}

// ClaimInput specifies the worker claiming a due step.
type ClaimInput struct {
	TaskID       string `json:"-"`
	Owner        string `json:"owner,omitempty"`
	Worker       string `json:"worker"`
	Target       string `json:"target,omitempty"`
	LeaseSeconds int64  `json:"lease_seconds,omitempty"`
}

// ClaimedStep represents a leased step returned to a worker after transaction commit.
type ClaimedStep struct {
	Owner         string `json:"owner"`
	TaskID        string `json:"task_id"`
	Step          string `json:"step"`
	Operation     string `json:"operation"`
	Target        string `json:"target"`
	Project       string `json:"project,omitempty"`
	InputRevision string `json:"revision"`
	PayloadJSON   string `json:"payload"`
	Generation    int64  `json:"generation"`
	Worker        string `json:"worker"`
	LeaseUntil    int64  `json:"lease_until"`
	OperationKey  string `json:"operation_key"`
}

// RenewInput refreshes an active lease before expiration.
type RenewInput struct {
	Owner        string `json:"-"`
	TaskID       string `json:"task_id"`
	Step         string `json:"step"`
	Worker       string `json:"worker"`
	Generation   int64  `json:"generation"`
	LeaseSeconds int64  `json:"lease_seconds,omitempty"`
}

// ReceiptInput commits an observed step outcome under generation and lease fencing.
type ReceiptInput struct {
	Owner        string          `json:"-"`
	TaskID       string          `json:"task_id"`
	Step         string          `json:"step"`
	Worker       string          `json:"worker"`
	Generation   int64           `json:"generation"`
	OperationKey string          `json:"operation_key"`
	Outcome      string          `json:"result"`
	ReceiptText  string          `json:"receipt"`
	OutcomeJSON  json.RawMessage `json:"evidence,omitempty"`
}

// ReconcileInput resolves an uncertain step after querying the destination by reference.
type ReconcileInput struct {
	Owner       string          `json:"-"`
	TaskID      string          `json:"task_id"`
	Step        string          `json:"step"`
	Destination string          `json:"destination_ref"`
	FinalResult string          `json:"result"`
	ReceiptText string          `json:"receipt"`
	OutcomeJSON json.RawMessage `json:"evidence,omitempty"`
}

// DrillReport summarizes an in-process execution of the Phase 2 reproducible drill.
type DrillReport struct {
	TasksCreated             int    `json:"tasks_created"`
	InitialEventsCreated     int    `json:"initial_events_created"`
	FirstTaskID              string `json:"first_task_id"`
	Gen1LeaseUntilMS         int64  `json:"gen1_lease_until_ms"`
	Gen2LeaseUntilMS         int64  `json:"gen2_lease_until_ms"`
	StaleGen1ReceiptRejected bool   `json:"stale_gen1_receipt_rejected"`
	Gen2ReceiptSucceeded     bool   `json:"gen2_receipt_succeeded"`
}

// Service coordinates durable queue operations on top of Store.
type Service struct {
	store *store.Store
}

// NewService constructs a task Service backed by st.
func NewService(st *store.Store) *Service {
	return &Service{store: st}
}

func (s *Service) nowMS() int64 {
	return s.store.Clock().NowUnixMS()
}

// CreateTask atomically persists a task, initial step, event, and pending outbox delivery.
func (s *Service) CreateTask(ctx context.Context, in CreateTaskInput) (CreateTaskResult, error) {
	var zero CreateTaskResult
	if strings.TrimSpace(in.Owner) == "" || strings.TrimSpace(in.RequestKey) == "" {
		return zero, fmt.Errorf("%w: owner and idempotency key are required", ErrInvalidRequest)
	}
	if !AllowedOperations[in.Operation] {
		return zero, fmt.Errorf("%w: unsupported operation %q", ErrInvalidRequest, in.Operation)
	}
	if strings.TrimSpace(in.Target) == "" || strings.TrimSpace(in.InputRevision) == "" {
		return zero, fmt.Errorf("%w: target and revision are required", ErrInvalidRequest)
	}

	payloadStr, err := normalizeJSON(in.Payload)
	if err != nil {
		return zero, fmt.Errorf("%w: invalid json payload: %v", ErrInvalidRequest, err)
	}
	ttl := in.TTLSeconds
	if ttl <= 0 {
		ttl = DefaultTTLSeconds
	}
	if ttl > 86400 {
		return zero, fmt.Errorf("%w: ttl_seconds exceeds 86400s cap", ErrInvalidRequest)
	}
	stepName := strings.TrimSpace(in.StepName)
	if stepName == "" {
		stepName = "execute"
	}

	metrics, err := s.store.Metrics(ctx)
	if err == nil && metrics.ReserveOnly95 {
		return zero, ErrStorageFull
	}

	digest := computeRequestDigest(in.Operation, in.Target, in.Project, in.InputRevision, payloadStr)
	now := s.nowMS()
	expires := now + ttl*1000

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return zero, fmt.Errorf("begin create task tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Fast check for existing idempotency key inside the write transaction.
	var existingID, existingDigest, existingState, existingReason string
	err = tx.QueryRowContext(
		ctx,
		`SELECT task, request_digest, state, reason FROM tasks WHERE owner = ? AND request_key = ?`,
		in.Owner,
		in.RequestKey,
	).Scan(&existingID, &existingDigest, &existingState, &existingReason)
	if err == nil {
		if existingDigest != digest {
			return zero, ErrIdempotencyConflict
		}
		var firstSeq int64
		_ = tx.QueryRowContext(
			ctx,
			`SELECT COALESCE(MIN(seq), 0) FROM events WHERE owner = ? AND task = ?`,
			in.Owner,
			existingID,
		).Scan(&firstSeq)
		return CreateTaskResult{
			TaskID:       existingID,
			State:        existingState,
			Seq:          firstSeq,
			Deduplicated: true,
			Reason:       existingReason,
		}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return zero, fmt.Errorf("lookup idempotency key: %w", err)
	}

	taskID := "T-" + uuid.NewString()[:12]
	opKey := taskID + "." + stepName + ".r0"

	initialState := "queued"
	if in.InitialState == "waiting_device" || in.InitialState == "waiting_approval" {
		initialState = in.InitialState
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO tasks(owner, task, request_key, request_digest, state, expires, operation, target, project, input_revision, payload_json, reason, created_utc, updated_utc, version)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)`,
		in.Owner,
		taskID,
		in.RequestKey,
		digest,
		initialState,
		expires,
		in.Operation,
		in.Target,
		in.Project,
		in.InputRevision,
		payloadStr,
		in.InitialReason,
		now,
		now,
	); err != nil {
		return zero, fmt.Errorf("insert task: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO steps(owner, task, step, generation, worker, lease_until, operation_key, receipt, step_state, due_utc, created_utc, updated_utc, outcome_json)
		 VALUES (?, ?, ?, 0, NULL, NULL, ?, NULL, 'queued', ?, ?, ?, '')`,
		in.Owner,
		taskID,
		stepName,
		opKey,
		now,
		now,
		now,
	); err != nil {
		return zero, fmt.Errorf("insert initial step: %w", err)
	}

	if in.Live != nil {
		if err := insertLiveTx(ctx, tx, in, taskID, now); err != nil {
			return zero, err
		}
	}
	evRes, err := tx.ExecContext(
		ctx,
		`INSERT INTO events(owner, task, kind, sent, payload_json, created_utc)
		 VALUES (?, ?, 'task.created', 0, ?, ?)`,
		in.Owner,
		taskID,
		fmt.Sprintf(`{"operation":%q,"step":%q}`, in.Operation, stepName),
		now,
	)
	if err != nil {
		return zero, fmt.Errorf("insert initial event: %w", err)
	}
	seq, _ := evRes.LastInsertId()

	deliveryID := "DLV-" + uuid.NewString()[:12]
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO outbox_deliveries(owner, delivery_id, task, event_seq, kind, state, attempts, created_utc, expires_utc)
		 VALUES (?, ?, ?, ?, 'task.created', 'pending', 0, ?, ?)`,
		in.Owner,
		deliveryID,
		taskID,
		seq,
		now,
		expires,
	); err != nil {
		return zero, fmt.Errorf("insert outbox delivery: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return zero, fmt.Errorf("commit create task: %w", err)
	}

	return CreateTaskResult{
		TaskID:       taskID,
		State:        initialState,
		Seq:          seq,
		Deduplicated: false,
		Reason:       in.InitialReason,
	}, nil
}

// ListTasks lists recent owner-scoped tasks ordered by most recently updated.
func (s *Service) ListTasks(ctx context.Context, owner string, limit int) ([]TaskView, error) {
	if strings.TrimSpace(owner) == "" {
		return nil, ErrInvalidRequest
	}
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT task FROM tasks WHERE owner = ? ORDER BY updated_utc DESC LIMIT ?`,
		owner, limit,
	)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	out := make([]TaskView, 0, len(ids))
	for _, id := range ids {
		view, err := s.GetTask(ctx, owner, id)
		if err != nil {
			return nil, err
		}
		out = append(out, view)
	}
	return out, nil
}

// GetTask loads an owner-scoped task view including steps and committed events.
func (s *Service) GetTask(ctx context.Context, owner, taskID string) (TaskView, error) {
	var view TaskView
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT task, operation, target, project, input_revision, state, expires, reason, created_utc, updated_utc
		 FROM tasks WHERE owner = ? AND task = ?`,
		owner,
		taskID,
	).Scan(
		&view.TaskID,
		&view.Operation,
		&view.Target,
		&view.Project,
		&view.InputRevision,
		&view.State,
		&view.Expires,
		&view.Reason,
		&view.CreatedUTC,
		&view.UpdatedUTC,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return view, ErrTaskNotFound
	}
	if err != nil {
		return view, fmt.Errorf("query task: %w", err)
	}

	stepRows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT step, step_state, generation, COALESCE(worker, ''), COALESCE(lease_until, 0), operation_key, COALESCE(receipt, ''), outcome_json
		 FROM steps WHERE owner = ? AND task = ? ORDER BY created_utc ASC, step ASC`,
		owner,
		taskID,
	)
	if err != nil {
		return view, fmt.Errorf("query steps: %w", err)
	}
	defer stepRows.Close()
	for stepRows.Next() {
		var sv StepView
		if err := stepRows.Scan(&sv.Step, &sv.State, &sv.Generation, &sv.Worker, &sv.LeaseUntil, &sv.OperationKey, &sv.Receipt, &sv.OutcomeJSON); err != nil {
			return view, err
		}
		view.Steps = append(view.Steps, sv)
	}
	if err := stepRows.Err(); err != nil {
		return view, err
	}

	evRows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT seq, task, kind, sent, payload_json, created_utc
		 FROM events WHERE owner = ? AND task = ? ORDER BY seq ASC`,
		owner,
		taskID,
	)
	if err != nil {
		return view, fmt.Errorf("query events: %w", err)
	}
	defer evRows.Close()
	for evRows.Next() {
		var ev EventView
		var sentInt int
		if err := evRows.Scan(&ev.Seq, &ev.TaskID, &ev.Kind, &sentInt, &ev.Payload, &ev.CreatedUTC); err != nil {
			return view, err
		}
		ev.Sent = sentInt == 1
		view.Events = append(view.Events, ev)
	}
	return view, evRows.Err()
}

// ListEvents returns owner-scoped ordered event deltas strictly after afterSeq.
func (s *Service) ListEvents(ctx context.Context, owner string, afterSeq int64, limit int) ([]EventView, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT seq, task, kind, sent, payload_json, created_utc
		 FROM events WHERE owner = ? AND seq > ? ORDER BY seq ASC LIMIT ?`,
		owner,
		afterSeq,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	defer rows.Close()
	var events []EventView
	for rows.Next() {
		var ev EventView
		var sentInt int
		if err := rows.Scan(&ev.Seq, &ev.TaskID, &ev.Kind, &sentInt, &ev.Payload, &ev.CreatedUTC); err != nil {
			return nil, err
		}
		ev.Sent = sentInt == 1
		events = append(events, ev)
	}
	return events, rows.Err()
}

// ClaimNextStep claims one due step under a short write transaction, increments generation,
// sets a bounded lease, and releases the transaction before any worker I/O.
func (s *Service) ClaimNextStep(ctx context.Context, in ClaimInput) (*ClaimedStep, error) {
	if strings.TrimSpace(in.Worker) == "" {
		return nil, fmt.Errorf("%w: worker identity is required", ErrInvalidRequest)
	}
	leaseSecs := in.LeaseSeconds
	if leaseSecs <= 0 {
		leaseSecs = DefaultLeaseSeconds
	}
	now := s.nowMS()
	leaseUntil := now + leaseSecs*1000

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin claim tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	query := `
		SELECT s.owner, s.task, s.step, s.generation, t.operation, t.target, t.project, t.input_revision, t.payload_json
		FROM steps s
		JOIN tasks t ON t.owner = s.owner AND t.task = s.task
		WHERE (t.state IN ('queued','running') OR (t.state = 'waiting_device' AND t.reason = 'NO_WORKER' AND (t.target = ? OR (t.target = 'cloud-worker' AND ? LIKE 'cloud-worker%'))))
		  AND t.expires > ?
		  AND s.receipt IS NULL
		  AND (? = '' OR t.target = ?)
		  AND (s.step_state = 'queued' OR (s.step_state = 'running' AND s.lease_until IS NOT NULL AND s.lease_until <= ?))
	`
	targetFilter := strings.TrimSpace(in.Target)
	args := []any{in.Worker, in.Worker, now, targetFilter, targetFilter, now}
	if strings.TrimSpace(in.Owner) != "" {
		query += ` AND s.owner = ?`
		args = append(args, in.Owner)
	}
	if in.TaskID != "" {
		query += " AND s.task = ?"
		args = append(args, in.TaskID)
	}
	query += ` ORDER BY s.due_utc ASC, t.created_utc ASC LIMIT 1`

	var claimed ClaimedStep
	var prevGen int64
	err = tx.QueryRowContext(ctx, query, args...).Scan(
		&claimed.Owner,
		&claimed.TaskID,
		&claimed.Step,
		&prevGen,
		&claimed.Operation,
		&claimed.Target,
		&claimed.Project,
		&claimed.InputRevision,
		&claimed.PayloadJSON,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoRunnableStep
	}
	if err != nil {
		return nil, fmt.Errorf("select due step: %w", err)
	}

	newGen := prevGen + 1
	newOpKey := fmt.Sprintf("%s.%s.r%d", claimed.TaskID, claimed.Step, newGen)
	res, err := tx.ExecContext(
		ctx,
		`UPDATE steps
		 SET generation = ?, worker = ?, lease_until = ?, operation_key = ?, step_state = 'running', updated_utc = ?
		 WHERE owner = ? AND task = ? AND step = ? AND generation = ? AND receipt IS NULL`,
		newGen,
		in.Worker,
		leaseUntil,
		newOpKey,
		now,
		claimed.Owner,
		claimed.TaskID,
		claimed.Step,
		prevGen,
	)
	if err != nil {
		return nil, fmt.Errorf("update claimed step: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected != 1 {
		return nil, ErrNoRunnableStep
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE tasks SET state = 'running', reason = CASE WHEN state = 'waiting_device' THEN '' ELSE reason END, updated_utc = ? WHERE owner = ? AND task = ? AND state IN ('queued','waiting_device')`,
		now,
		claimed.Owner,
		claimed.TaskID,
	); err != nil {
		return nil, fmt.Errorf("mark task running: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO events(owner, task, kind, sent, payload_json, created_utc)
		 VALUES (?, ?, 'step.claimed', 0, ?, ?)`,
		claimed.Owner,
		claimed.TaskID,
		fmt.Sprintf(`{"step":%q,"generation":%d,"worker":%q}`, claimed.Step, newGen, in.Worker),
		now,
	); err != nil {
		return nil, fmt.Errorf("insert claim event: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit claim: %w", err)
	}

	claimed.Generation = newGen
	claimed.Worker = in.Worker
	claimed.LeaseUntil = leaseUntil
	claimed.OperationKey = newOpKey
	return &claimed, nil
}

// RenewStep extends an active lease only if worker, generation, and expiry still match.
func (s *Service) RenewStep(ctx context.Context, in RenewInput) (int64, error) {
	if strings.TrimSpace(in.Owner) == "" || strings.TrimSpace(in.TaskID) == "" || strings.TrimSpace(in.Step) == "" || strings.TrimSpace(in.Worker) == "" {
		return 0, fmt.Errorf("%w: owner, task_id, step, and worker are required", ErrInvalidRequest)
	}
	leaseSecs := in.LeaseSeconds
	if leaseSecs <= 0 {
		leaseSecs = DefaultLeaseSeconds
	}
	now := s.nowMS()
	newLease := now + leaseSecs*1000

	res, err := s.store.Writer().ExecContext(
		ctx,
		`UPDATE steps
		 SET lease_until = ?, updated_utc = ?
		 WHERE owner = ? AND task = ? AND step = ? AND generation = ? AND worker = ? AND lease_until > ? AND receipt IS NULL AND step_state = 'running'`,
		newLease,
		now,
		in.Owner,
		in.TaskID,
		in.Step,
		in.Generation,
		in.Worker,
		now,
	)
	if err != nil {
		return 0, fmt.Errorf("renew step: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected != 1 {
		return 0, ErrStaleLease
	}
	return newLease, nil
}

// SubmitReceipt commits a step result strictly fenced by generation, worker, and active lease.
func (s *Service) SubmitReceipt(ctx context.Context, in ReceiptInput) error {
	if live, err := s.IsLive(ctx, in.Owner, in.TaskID); err != nil {
		return err
	} else if live {
		return ErrInvalidRequest
	}
	if strings.TrimSpace(in.Owner) == "" || strings.TrimSpace(in.TaskID) == "" || strings.TrimSpace(in.Step) == "" || strings.TrimSpace(in.Worker) == "" {
		return fmt.Errorf("%w: owner, task_id, step, and worker are required", ErrInvalidRequest)
	}
	var stepState, taskState, evKind string
	switch in.Outcome {
	case "verified":
		stepState = "succeeded"
		taskState = "succeeded"
		evKind = "step.verified"
	case "failed":
		stepState = "failed"
		taskState = "failed"
		evKind = "step.failed"
	case "uncertain":
		stepState = "uncertain"
		taskState = "uncertain"
		evKind = "step.uncertain"
	default:
		return fmt.Errorf("%w: invalid receipt outcome %q", ErrInvalidRequest, in.Outcome)
	}

	evidenceStr, err := normalizeJSON(in.OutcomeJSON)
	if err != nil {
		return fmt.Errorf("%w: invalid evidence json: %v", ErrInvalidRequest, err)
	}
	receiptText := strings.TrimSpace(in.ReceiptText)
	if receiptText == "" {
		receiptText = in.Outcome
	}

	now := s.nowMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin receipt tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(
		ctx,
		`UPDATE steps
		 SET receipt = ?, outcome_json = ?, step_state = ?, updated_utc = ?
		 WHERE owner = ? AND task = ? AND step = ? AND generation = ? AND worker = ? AND lease_until > ? AND receipt IS NULL AND step_state = 'running'`,
		receiptText,
		evidenceStr,
		stepState,
		now,
		in.Owner,
		in.TaskID,
		in.Step,
		in.Generation,
		in.Worker,
		now,
	)
	if err != nil {
		return fmt.Errorf("update step receipt: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected != 1 {
		return ErrStaleLease
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE tasks SET state = ?, reason = ?, updated_utc = ?, version = version + 1
		 WHERE owner = ? AND task = ? AND state NOT IN ('cancelled','succeeded','failed')`,
		taskState,
		receiptText,
		now,
		in.Owner,
		in.TaskID,
	); err != nil {
		return fmt.Errorf("update task state from receipt: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO events(owner, task, kind, sent, payload_json, created_utc)
		 VALUES (?, ?, ?, 0, ?, ?)`,
		in.Owner,
		in.TaskID,
		evKind,
		fmt.Sprintf(`{"step":%q,"generation":%d,"result":%q}`, in.Step, in.Generation, in.Outcome),
		now,
	); err != nil {
		return fmt.Errorf("insert receipt event: %w", err)
	}

	return tx.Commit()
}

// ReconcileUncertainStep resolves an ambiguous external outcome after inspecting destination state.
func (s *Service) ReconcileUncertainStep(ctx context.Context, in ReconcileInput) error {
	if live, err := s.IsLive(ctx, in.Owner, in.TaskID); err != nil {
		return err
	} else if live {
		return ErrInvalidRequest
	}
	if strings.TrimSpace(in.Destination) == "" {
		return fmt.Errorf("%w: destination_ref is required for reconciliation", ErrInvalidRequest)
	}
	var stepState, taskState string
	switch in.FinalResult {
	case "verified":
		stepState = "succeeded"
		taskState = "succeeded"
	case "failed":
		stepState = "failed"
		taskState = "failed"
	default:
		return fmt.Errorf("%w: reconciliation result must be verified or failed", ErrInvalidRequest)
	}
	evidenceStr, err := normalizeJSON(in.OutcomeJSON)
	if err != nil {
		return fmt.Errorf("%w: invalid evidence json: %v", ErrInvalidRequest, err)
	}

	now := s.nowMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(
		ctx,
		`UPDATE steps SET step_state = ?, receipt = ?, outcome_json = ?, updated_utc = ?
		 WHERE owner = ? AND task = ? AND step = ? AND step_state = 'uncertain'`,
		stepState,
		in.ReceiptText,
		evidenceStr,
		now,
		in.Owner,
		in.TaskID,
		in.Step,
	)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected != 1 {
		return ErrInvalidReconciliation
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE tasks SET state = ?, reason = ?, updated_utc = ?, version = version + 1 WHERE owner = ? AND task = ?`,
		taskState,
		"reconciled:"+in.Destination,
		now,
		in.Owner,
		in.TaskID,
	); err != nil {
		return err
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO events(owner, task, kind, sent, payload_json, created_utc)
		 VALUES (?, ?, 'step.reconciled', 0, ?, ?)`,
		in.Owner,
		in.TaskID,
		fmt.Sprintf(`{"step":%q,"destination":%q,"result":%q}`, in.Step, in.Destination, in.FinalResult),
		now,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// CancelTask cancels an unstarted task immediately or marks a running task as cancelling.
func (s *Service) CancelTask(ctx context.Context, owner, taskID, reason string) (string, error) {
	now := s.nowMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	var current string
	err = tx.QueryRowContext(
		ctx,
		`SELECT state FROM tasks WHERE owner = ? AND task = ?`,
		owner,
		taskID,
	).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrTaskNotFound
	}
	if err != nil {
		return "", err
	}

	switch current {
	case "succeeded", "failed", "cancelled", "expired":
		return current, nil
	}

	nextState := "cancelled"
	if current == "running" || current == "verifying" || current == "cancelling" {
		nextState = "cancelling"
	}

	var live bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM live_runs WHERE owner=? AND task=?)", owner, taskID).Scan(&live); err != nil {
		return "", err
	}
	if live {
		nextState = "cancelled"
		for _, q := range []string{
			"UPDATE work_graphs SET status='cancelled',updated_utc=? WHERE owner=? AND graph_id=?",
			"UPDATE work_nodes SET status='cancelled',updated_utc=? WHERE owner=? AND graph_id=? AND status!='verified'",
			"UPDATE steps SET step_state='cancelled',lease_until=NULL,updated_utc=? WHERE owner=? AND task=?",
		} {
			if _, err := tx.ExecContext(ctx, q, now, owner, taskID); err != nil {
				return "", err
			}
		}
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE tasks SET state = ?, reason = ?, updated_utc = ?, version = version + 1 WHERE owner = ? AND task = ?`,
		nextState,
		reason,
		now,
		owner,
		taskID,
	); err != nil {
		return "", err
	}

	if nextState == "cancelled" {
		_, _ = tx.ExecContext(
			ctx,
			`UPDATE steps SET step_state = 'cancelled', updated_utc = ? WHERE owner = ? AND task = ? AND step_state = 'queued'`,
			now,
			owner,
			taskID,
		)
		_, _ = tx.ExecContext(
			ctx,
			`UPDATE outbox_deliveries SET state = 'cancelled' WHERE owner = ? AND task = ? AND state = 'pending'`,
			owner,
			taskID,
		)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO events(owner, task, kind, sent, payload_json, created_utc) VALUES (?, ?, 'task.cancelled', 0, ?, ?)`,
		owner,
		taskID,
		fmt.Sprintf(`{"state":%q,"reason":%q}`, nextState, reason),
		now,
	); err != nil {
		return "", err
	}

	if err := tx.Commit(); err != nil {
		return "", err
	}
	return nextState, nil
}

// RunPhase2Drill executes the deterministic Phase 2 reproducible drill:
// freeze clock -> 10 concurrent identical submits -> lease 1 expires -> claim gen 2 -> reject gen 1 receipt.
func RunPhase2Drill(ctx context.Context, st *store.Store, clk *clock.FakeClock, owner string) (DrillReport, error) {
	var rep DrillReport
	if err := st.EnsureOwner(ctx, owner, "Phase 2 Drill Owner"); err != nil {
		return rep, err
	}
	svc := NewService(st)
	clk.SetUnixMS(0)

	input := CreateTaskInput{
		Owner:         owner,
		RequestKey:    "phase2-drill-key-001",
		Operation:     "project.preview",
		Target:        "cloud-worker",
		Project:       "beunwrapd-fixture",
		InputRevision: "demo-r1",
		Payload:       json.RawMessage(`{"widths_px":[360,390,1440],"publish":false}`),
		TTLSeconds:    900,
		StepName:      "inspect",
	}

	var wg sync.WaitGroup
	results := make([]CreateTaskResult, 10)
	errs := make([]error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = svc.CreateTask(ctx, input)
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			return rep, fmt.Errorf("concurrent submit %d: %w", i, err)
		}
		if rep.FirstTaskID == "" {
			rep.FirstTaskID = results[i].TaskID
		} else if results[i].TaskID != rep.FirstTaskID {
			return rep, fmt.Errorf("idempotency broken: %s != %s", results[i].TaskID, rep.FirstTaskID)
		}
	}

	_ = st.Reader().QueryRowContext(ctx, `SELECT count(*) FROM tasks WHERE owner = ?`, owner).Scan(&rep.TasksCreated)
	_ = st.Reader().QueryRowContext(ctx, `SELECT count(*) FROM events WHERE owner = ? AND kind = 'task.created'`, owner).Scan(&rep.InitialEventsCreated)

	// Claim generation 1 at t=0 (expires at t=60_000ms).
	claim1, err := svc.ClaimNextStep(ctx, ClaimInput{Owner: owner, Worker: "worker-one", LeaseSeconds: 60})
	if err != nil {
		return rep, fmt.Errorf("claim gen 1: %w", err)
	}
	rep.Gen1LeaseUntilMS = claim1.LeaseUntil

	// Advance clock past lease 1 expiry and claim generation 2 from worker-two.
	clk.AdvanceMS(61_000)
	claim2, err := svc.ClaimNextStep(ctx, ClaimInput{Owner: owner, Worker: "worker-two", LeaseSeconds: 60})
	if err != nil {
		return rep, fmt.Errorf("claim gen 2: %w", err)
	}
	rep.Gen2LeaseUntilMS = claim2.LeaseUntil

	// Submit stale generation 1 receipt; must be rejected with ErrStaleLease.
	staleErr := svc.SubmitReceipt(ctx, ReceiptInput{
		Owner:        owner,
		TaskID:       claim1.TaskID,
		Step:         claim1.Step,
		Worker:       claim1.Worker,
		Generation:   claim1.Generation,
		OperationKey: claim1.OperationKey,
		Outcome:      "verified",
		ReceiptText:  "stale-gen1",
	})
	rep.StaleGen1ReceiptRejected = errors.Is(staleErr, ErrStaleLease)
	if !rep.StaleGen1ReceiptRejected {
		return rep, fmt.Errorf("expected ErrStaleLease for gen 1, got %v", staleErr)
	}

	// Verify generation 2 still completes cleanly.
	if err := svc.SubmitReceipt(ctx, ReceiptInput{
		Owner:        owner,
		TaskID:       claim2.TaskID,
		Step:         claim2.Step,
		Worker:       claim2.Worker,
		Generation:   claim2.Generation,
		OperationKey: claim2.OperationKey,
		Outcome:      "verified",
		ReceiptText:  "verified-gen2",
		OutcomeJSON:  json.RawMessage(`{"overflow_detected":true}`),
	}); err != nil {
		return rep, fmt.Errorf("submit gen 2 receipt: %w", err)
	}
	rep.Gen2ReceiptSucceeded = true
	return rep, nil
}

func normalizeJSON(raw json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "{}", nil
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, trimmed); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func computeRequestDigest(op, target, project, rev, payload string) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s|%s|%s|%s|%s", op, target, project, rev, payload)
	return hex.EncodeToString(h.Sum(nil))
}
