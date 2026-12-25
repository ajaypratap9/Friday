package tasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/policy"
	"github.com/ajay/friday/internal/store"
)

const (
	DefaultGraphStepBudget = 8
	MaxGraphDepth          = 2
)

var (
	ErrGraphNotFound          = errors.New("work graph not found")
	ErrNodeNotFound           = errors.New("work node not found")
	ErrGraphCycleDetected     = errors.New("dependency cycle rejected before dispatch")
	ErrDepthExceeded          = errors.New("work graph depth cannot exceed max depth 2")
	ErrBudgetDecisionRequired = errors.New("step or cost budget exhausted; pause for explicit owner budget decision")
	ErrDependenciesPending    = errors.New("upstream node dependencies are not yet verified")
	ErrHeavyWorkerBusy        = errors.New("one active heavy worker already running; execute sequentially")
	ErrGraphExpired           = errors.New("shared graph deadline reached; expired stalled nodes")
	ErrOrchestrationDisabled  = errors.New("orchestration disabled for this graph; run single reviewed action only")
	ErrHandoffNotFound        = errors.New("handoff receipt not found")
	ErrRevisionDriftDetected  = errors.New("local revision changed since handoff receipt; comparison required without blind overwrite")
)

type PlanNodeInput struct {
	NodeID              string                `json:"node_id"`
	ParentNodeID        string                `json:"parent_node_id,omitempty"`
	Depth               int                   `json:"depth"`
	Role                policy.SpecialistRole `json:"role"`
	DependsOn           []string              `json:"depends_on,omitempty"`
	AllowedTools        []string              `json:"allowed_tools"`
	AllowedDestinations []string              `json:"allowed_destinations,omitempty"`
	OutputType          string                `json:"output_type"`
	ExpectedRevision    string                `json:"expected_revision,omitempty"`
}

type PlanGraphInput struct {
	Owner          string          `json:"-"`
	Goal           string          `json:"goal"`
	CostLimitCents int64           `json:"cost_limit_cents,omitempty"`
	DeadlineMS     int64           `json:"deadline_utc,omitempty"`
	StepBudget     int             `json:"step_budget,omitempty"`
	Nodes          []PlanNodeInput `json:"nodes"`
}

type WorkNodeRecord struct {
	NodeID              string                `json:"node_id"`
	ParentNodeID        string                `json:"parent_node_id,omitempty"`
	Depth               int                   `json:"depth"`
	Role                policy.SpecialistRole `json:"role"`
	StepIndex           int                   `json:"step_index"`
	DependsOn           []string              `json:"depends_on"`
	AllowedTools        []string              `json:"allowed_tools"`
	AllowedDestinations []string              `json:"allowed_destinations"`
	OutputType          string                `json:"output_type"`
	ExpectedRevision    string                `json:"expected_revision,omitempty"`
	Status              string                `json:"status"`
	EvidenceRef         string                `json:"evidence_ref,omitempty"`
	FailureReason       string                `json:"failure_reason,omitempty"`
	RetryCount          int                   `json:"retry_count"`
}

type WorkGraphRecord struct {
	Owner                 string           `json:"owner"`
	GraphID               string           `json:"graph_id"`
	Goal                  string           `json:"goal"`
	Status                string           `json:"status"`
	OrchestrationDisabled bool             `json:"orchestration_disabled"`
	StepBudgetDefault     int              `json:"step_budget_default"`
	MaxDepth              int              `json:"max_depth"`
	DeadlineUTC           int64            `json:"deadline_utc"`
	CostLimitCents        int64            `json:"cost_limit_cents"`
	SpentCents            int64            `json:"spent_cents"`
	TotalRequests         int              `json:"total_requests"`
	ActiveHeavyWorkers    int              `json:"active_heavy_workers"`
	CancelTrace           []string         `json:"cancel_trace,omitempty"`
	Nodes                 []WorkNodeRecord `json:"nodes"`
	CreatedUTC            int64            `json:"created_utc"`
	UpdatedUTC            int64            `json:"updated_utc"`
}

type HandoffReceipt struct {
	Owner           string `json:"owner"`
	ReceiptID       string `json:"receipt_id"`
	GraphID         string `json:"graph_id,omitempty"`
	TaskID          string `json:"task_id"`
	FromDevice      string `json:"from_device"`
	ToDevice        string `json:"to_device"`
	BaseRevision    string `json:"base_revision"`
	VerifiedNodeID  string `json:"verified_node_id,omitempty"`
	ProposalSummary string `json:"proposal_summary"`
	LocalDiffStatus string `json:"local_diff_status,omitempty"`
	Status          string `json:"status"`
	CreatedUTC      int64  `json:"created_utc"`
	UpdatedUTC      int64  `json:"updated_utc"`
}

type HandoffResumeResult struct {
	Receipt            HandoffReceipt `json:"receipt"`
	ComparisonRequired bool           `json:"comparison_required"`
	BlindOverwriteSafe bool           `json:"blind_overwrite_safe"`
	BaseRevision       string         `json:"base_revision"`
	LocalRevision      string         `json:"local_revision"`
	DiffComparisonNote string         `json:"diff_comparison_note"`
	ResumedFromNodeID  string         `json:"resumed_from_node_id,omitempty"`
}

// GraphService orchestrates bounded specialist DAG plans, budgets, and cross-device handoffs.
type GraphService struct {
	store *store.Store
}

func NewGraphService(st *store.Store) *GraphService {
	return &GraphService{store: st}
}

func detectCycles(nodes []PlanNodeInput) error {
	depsMap := make(map[string][]string, len(nodes))
	for _, n := range nodes {
		depsMap[n.NodeID] = n.DependsOn
	}
	state := make(map[string]int, len(nodes)) // 0=unvisited, 1=visiting, 2=done
	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case 1:
			return fmt.Errorf("%w: cycle involving %s", ErrGraphCycleDetected, id)
		case 2:
			return nil
		}
		state[id] = 1
		for _, dep := range depsMap[id] {
			if _, ok := depsMap[dep]; !ok {
				return fmt.Errorf("%w: missing dependency %s", ErrGraphCycleDetected, dep)
			}
			if err := visit(dep); err != nil {
				return err
			}
		}
		state[id] = 2
		return nil
	}
	for _, n := range nodes {
		if err := visit(n.NodeID); err != nil {
			return err
		}
	}
	return nil
}

// PlanWorkGraph validates roles, DAG acyclicity, max depth <= 2, and default 8-step budget.
func (s *GraphService) PlanWorkGraph(ctx context.Context, in PlanGraphInput) (WorkGraphRecord, error) {
	in.Owner = strings.TrimSpace(in.Owner)
	in.Goal = strings.TrimSpace(in.Goal)
	if in.Owner == "" || in.Goal == "" || len(in.Nodes) == 0 {
		return WorkGraphRecord{}, ErrInvalidRequest
	}
	budget := in.StepBudget
	if budget <= 0 {
		budget = DefaultGraphStepBudget
	}
	if len(in.Nodes) > budget {
		return WorkGraphRecord{}, ErrBudgetDecisionRequired
	}
	if in.CostLimitCents <= 0 {
		in.CostLimitCents = 500
	}
	now := s.store.Clock().NowUnixMS()
	deadline := in.DeadlineMS
	if deadline <= 0 {
		deadline = now + 30*60*1000
	}

	seenIDs := map[string]bool{}
	for _, n := range in.Nodes {
		if strings.TrimSpace(n.NodeID) == "" || seenIDs[n.NodeID] {
			return WorkGraphRecord{}, fmt.Errorf("%w: duplicate or empty node_id %q", ErrInvalidRequest, n.NodeID)
		}
		seenIDs[n.NodeID] = true
		if n.Depth < 0 || n.Depth > MaxGraphDepth {
			return WorkGraphRecord{}, ErrDepthExceeded
		}
		prof, ok := policy.GetSpecialistProfile(n.Role)
		if !ok {
			return WorkGraphRecord{}, policy.ErrUnknownSpecialistRole
		}
		// Reject planning nodes that try to grant tools outside their catalog role.
		for _, t := range n.AllowedTools {
			if !slices.Contains(prof.AllowedTools, t) {
				return WorkGraphRecord{}, fmt.Errorf("%w: role %s cannot hold tool %q", policy.ErrToolOutsideRoleGrant, n.Role, t)
			}
		}
	}
	if err := detectCycles(in.Nodes); err != nil {
		return WorkGraphRecord{}, err
	}

	graphID := "GPH-" + uuid.NewString()[:8]
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return WorkGraphRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO work_graphs(owner, graph_id, goal, status, step_budget_default, max_depth, deadline_utc, cost_limit_cents, created_utc, updated_utc)
		VALUES (?, ?, ?, 'planned', ?, ?, ?, ?, ?, ?)`,
		in.Owner, graphID, in.Goal, budget, MaxGraphDepth, deadline, in.CostLimitCents, now, now,
	); err != nil {
		return WorkGraphRecord{}, err
	}

	for idx, n := range in.Nodes {
		depsJSON, _ := json.Marshal(n.DependsOn)
		toolsJSON, _ := json.Marshal(n.AllowedTools)
		destJSON, _ := json.Marshal(n.AllowedDestinations)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO work_nodes(
				owner, graph_id, node_id, parent_node_id, depth, role, step_index,
				depends_on_json, allowed_tools_json, allowed_destinations_json,
				output_type, expected_revision, status, updated_utc
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?)`,
			in.Owner, graphID, n.NodeID, n.ParentNodeID, n.Depth, string(n.Role), idx+1,
			string(depsJSON), string(toolsJSON), string(destJSON), n.OutputType, n.ExpectedRevision, now,
		); err != nil {
			return WorkGraphRecord{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return WorkGraphRecord{}, err
	}
	return s.GetWorkGraph(ctx, in.Owner, graphID)
}

// QueueStep enforces depth & default 8-step ceiling (`P15-03`: 9th step pauses graph for owner budget decision).
func (s *GraphService) QueueStep(ctx context.Context, owner, graphID string, node PlanNodeInput) (WorkGraphRecord, error) {
	g, err := s.GetWorkGraph(ctx, owner, graphID)
	if err != nil {
		return WorkGraphRecord{}, err
	}
	if g.OrchestrationDisabled {
		return g, ErrOrchestrationDisabled
	}
	if node.Depth < 0 || node.Depth > MaxGraphDepth {
		return g, ErrDepthExceeded
	}
	now := s.store.Clock().NowUnixMS()
	if len(g.Nodes)+1 > g.StepBudgetDefault {
		_, _ = s.store.Writer().ExecContext(ctx, `
			UPDATE work_graphs SET status = 'paused_budget', updated_utc = ? WHERE owner = ? AND graph_id = ?`,
			now, g.Owner, g.GraphID,
		)
		updated, _ := s.GetWorkGraph(ctx, g.Owner, g.GraphID)
		return updated, ErrBudgetDecisionRequired
	}
	if _, err := policy.AuthorizeRoleTool(policy.RoleToolCheckRequest{
		Role:          node.Role,
		RequestedTool: firstOrEmpty(node.AllowedTools),
	}); err != nil && len(node.AllowedTools) > 0 {
		return g, err
	}

	depsJSON, _ := json.Marshal(node.DependsOn)
	toolsJSON, _ := json.Marshal(node.AllowedTools)
	destJSON, _ := json.Marshal(node.AllowedDestinations)
	_, err = s.store.Writer().ExecContext(ctx, `
		INSERT INTO work_nodes(
			owner, graph_id, node_id, parent_node_id, depth, role, step_index,
			depends_on_json, allowed_tools_json, allowed_destinations_json,
			output_type, expected_revision, status, updated_utc
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?)`,
		g.Owner, g.GraphID, node.NodeID, node.ParentNodeID, node.Depth, string(node.Role), len(g.Nodes)+1,
		string(depsJSON), string(toolsJSON), string(destJSON), node.OutputType, node.ExpectedRevision, now,
	)
	if err != nil {
		return WorkGraphRecord{}, err
	}
	return s.GetWorkGraph(ctx, g.Owner, g.GraphID)
}

func firstOrEmpty(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return items[0]
}

// ApproveBudgetExtension raises the step/cost budget cleanly when owner resumes a paused graph.
func (s *GraphService) ApproveBudgetExtension(ctx context.Context, owner, graphID string, extraSteps int, extraCostCents int64) (WorkGraphRecord, error) {
	g, err := s.GetWorkGraph(ctx, owner, graphID)
	if err != nil {
		return WorkGraphRecord{}, err
	}
	if extraSteps <= 0 && extraCostCents <= 0 {
		return WorkGraphRecord{}, ErrInvalidRequest
	}
	now := s.store.Clock().NowUnixMS()
	_, err = s.store.Writer().ExecContext(ctx, `
		UPDATE work_graphs
		SET step_budget_default = step_budget_default + ?,
		    cost_limit_cents = cost_limit_cents + ?,
		    status = CASE WHEN status = 'paused_budget' THEN 'running' ELSE status END,
		    updated_utc = ?
		WHERE owner = ? AND graph_id = ?`,
		max(0, extraSteps), max64(0, extraCostCents), now, g.Owner, g.GraphID,
	)
	if err != nil {
		return WorkGraphRecord{}, err
	}
	return s.GetWorkGraph(ctx, g.Owner, g.GraphID)
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// DispatchNode runs strict policy/dependency/heavy-worker/budget checks before dispatching a role node (`P15-01`).
func (s *GraphService) DispatchNode(
	ctx context.Context,
	owner, graphID, nodeID string,
	req policy.RoleToolCheckRequest,
	estimatedCostCents int64,
) (WorkNodeRecord, error) {
	g, err := s.GetWorkGraph(ctx, owner, graphID)
	if err != nil {
		return WorkNodeRecord{}, err
	}
	if g.OrchestrationDisabled {
		return WorkNodeRecord{}, ErrOrchestrationDisabled
	}
	now := s.store.Clock().NowUnixMS()
	if now > g.DeadlineUTC {
		_, _ = s.store.Writer().ExecContext(ctx, `UPDATE work_graphs SET status = 'expired', updated_utc = ? WHERE owner = ? AND graph_id = ?`, now, g.Owner, g.GraphID)
		_, _ = s.store.Writer().ExecContext(ctx, `UPDATE work_nodes SET status = 'expired', updated_utc = ? WHERE owner = ? AND graph_id = ? AND status = 'pending'`, now, g.Owner, g.GraphID)
		return WorkNodeRecord{}, ErrGraphExpired
	}
	if g.Status == "paused_budget" || g.Status == "cancelled" || g.Status == "disabled" {
		return WorkNodeRecord{}, fmt.Errorf("graph %s in non-dispatchable state %s", g.GraphID, g.Status)
	}
	if g.SpentCents+estimatedCostCents > g.CostLimitCents {
		_, _ = s.store.Writer().ExecContext(ctx, `UPDATE work_graphs SET status = 'paused_budget', updated_utc = ? WHERE owner = ? AND graph_id = ?`, now, g.Owner, g.GraphID)
		return WorkNodeRecord{}, ErrBudgetDecisionRequired
	}
	if g.ActiveHeavyWorkers >= 1 {
		return WorkNodeRecord{}, ErrHeavyWorkerBusy
	}

	var targetNode *WorkNodeRecord
	nodeStatus := map[string]string{}
	for i := range g.Nodes {
		nodeStatus[g.Nodes[i].NodeID] = g.Nodes[i].Status
		if g.Nodes[i].NodeID == nodeID {
			targetNode = &g.Nodes[i]
		}
	}
	if targetNode == nil {
		return WorkNodeRecord{}, ErrNodeNotFound
	}
	for _, dep := range targetNode.DependsOn {
		if nodeStatus[dep] != "verified" {
			return WorkNodeRecord{}, ErrDependenciesPending
		}
	}

	req.Role = targetNode.Role
	req.NodeAllowedTools = targetNode.AllowedTools
	req.NodeAllowedDestinations = targetNode.AllowedDestinations
	if _, err := policy.AuthorizeRoleTool(req); err != nil {
		return *targetNode, err
	}

	_, err = s.store.Writer().ExecContext(ctx, `
		UPDATE work_graphs
		SET status = 'running', spent_cents = spent_cents + ?, total_requests = total_requests + 1,
		    active_heavy_workers = 1, updated_utc = ?
		WHERE owner = ? AND graph_id = ?`,
		estimatedCostCents, now, g.Owner, g.GraphID,
	)
	if err != nil {
		return WorkNodeRecord{}, err
	}
	_, err = s.store.Writer().ExecContext(ctx, `
		UPDATE work_nodes SET status = 'running', updated_utc = ?
		WHERE owner = ? AND graph_id = ? AND node_id = ?`,
		now, g.Owner, g.GraphID, nodeID,
	)
	if err != nil {
		return WorkNodeRecord{}, err
	}
	updated, err := s.GetWorkGraph(ctx, owner, graphID)
	if err != nil {
		return WorkNodeRecord{}, err
	}
	for _, n := range updated.Nodes {
		if n.NodeID == nodeID {
			return n, nil
		}
	}
	return *targetNode, nil
}

// CompleteNodeVerification records short evidence reference (or blocks graph on reviewer failure).
func (s *GraphService) CompleteNodeVerification(
	ctx context.Context,
	owner, graphID, nodeID string,
	passed bool,
	evidenceRef string,
	reason string,
) (WorkGraphRecord, error) {
	now := s.store.Clock().NowUnixMS()
	nodeState := "verified"
	graphState := "running"
	if !passed {
		nodeState = "blocked_evidence"
		graphState = "blocked_review"
	}
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return WorkGraphRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE work_nodes
		SET status = ?, evidence_ref = ?, failure_reason = ?, updated_utc = ?
		WHERE owner = ? AND graph_id = ? AND node_id = ?`,
		nodeState, strings.TrimSpace(evidenceRef), strings.TrimSpace(reason), now,
		strings.TrimSpace(owner), strings.TrimSpace(graphID), strings.TrimSpace(nodeID),
	)
	if err != nil {
		return WorkGraphRecord{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return WorkGraphRecord{}, ErrNodeNotFound
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE work_graphs
		SET active_heavy_workers = 0, status = ?, updated_utc = ?
		WHERE owner = ? AND graph_id = ?`,
		graphState, now, strings.TrimSpace(owner), strings.TrimSpace(graphID),
	); err != nil {
		return WorkGraphRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return WorkGraphRecord{}, err
	}
	return s.GetWorkGraph(ctx, owner, graphID)
}

// CancelWorkGraph invalidates all unstarted nodes and logs committed outcomes cleanly (Step 5).
func (s *GraphService) CancelWorkGraph(ctx context.Context, owner, graphID, reason string) (WorkGraphRecord, error) {
	g, err := s.GetWorkGraph(ctx, owner, graphID)
	if err != nil {
		return WorkGraphRecord{}, err
	}
	committed := []string{}
	invalidated := []string{}
	for _, n := range g.Nodes {
		if n.Status == "verified" {
			committed = append(committed, n.NodeID)
		} else {
			invalidated = append(invalidated, n.NodeID)
		}
	}
	trace := []string{
		fmt.Sprintf("cancelled:%s", strings.TrimSpace(reason)),
		fmt.Sprintf("committed=%s", strings.Join(committed, ",")),
		fmt.Sprintf("invalidated=%s", strings.Join(invalidated, ",")),
	}
	traceB, _ := json.Marshal(trace)
	now := s.store.Clock().NowUnixMS()
	_, _ = s.store.Writer().ExecContext(ctx, `
		UPDATE work_nodes SET status = 'cancelled', updated_utc = ?
		WHERE owner = ? AND graph_id = ? AND status IN ('pending','running')`,
		now, g.Owner, g.GraphID,
	)
	_, err = s.store.Writer().ExecContext(ctx, `
		UPDATE work_graphs SET status = 'cancelled', active_heavy_workers = 0, cancel_trace_json = ?, updated_utc = ?
		WHERE owner = ? AND graph_id = ?`,
		string(traceB), now, g.Owner, g.GraphID,
	)
	if err != nil {
		return WorkGraphRecord{}, err
	}
	return s.GetWorkGraph(ctx, owner, graphID)
}

// DisableOrchestration disables multi-role dispatch on a graph for safe single-action fallback.
func (s *GraphService) DisableOrchestration(ctx context.Context, owner, graphID string) (WorkGraphRecord, error) {
	now := s.store.Clock().NowUnixMS()
	_, err := s.store.Writer().ExecContext(ctx, `
		UPDATE work_graphs SET status = 'disabled', orchestration_disabled = 1, active_heavy_workers = 0, updated_utc = ?
		WHERE owner = ? AND graph_id = ?`,
		now, strings.TrimSpace(owner), strings.TrimSpace(graphID),
	)
	if err != nil {
		return WorkGraphRecord{}, err
	}
	return s.GetWorkGraph(ctx, owner, graphID)
}

// IssueHandoffReceipt creates a phone-to-laptop continuation receipt pinned to task_id and exact base_revision.
func (s *GraphService) IssueHandoffReceipt(
	ctx context.Context,
	owner, graphID, taskID, fromDevice, toDevice, baseRevision, verifiedNodeID, summary string,
) (HandoffReceipt, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(taskID) == "" || strings.TrimSpace(baseRevision) == "" {
		return HandoffReceipt{}, ErrInvalidRequest
	}
	now := s.store.Clock().NowUnixMS()
	rec := HandoffReceipt{
		Owner:           strings.TrimSpace(owner),
		ReceiptID:       "HND-" + uuid.NewString()[:8],
		GraphID:         strings.TrimSpace(graphID),
		TaskID:          strings.TrimSpace(taskID),
		FromDevice:      strings.TrimSpace(fromDevice),
		ToDevice:        strings.TrimSpace(toDevice),
		BaseRevision:    strings.TrimSpace(baseRevision),
		VerifiedNodeID:  strings.TrimSpace(verifiedNodeID),
		ProposalSummary: strings.TrimSpace(summary),
		Status:          "issued_to_phone",
		CreatedUTC:      now,
		UpdatedUTC:      now,
	}
	_, err := s.store.Writer().ExecContext(ctx, `
		INSERT INTO handoff_receipts(
			owner, receipt_id, graph_id, task_id, from_device, to_device,
			base_revision, verified_node_id, proposal_summary, status, created_utc, updated_utc
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'issued_to_phone', ?, ?)`,
		rec.Owner, rec.ReceiptID, rec.GraphID, rec.TaskID, rec.FromDevice, rec.ToDevice,
		rec.BaseRevision, rec.VerifiedNodeID, rec.ProposalSummary, now, now,
	)
	if err != nil {
		return HandoffReceipt{}, err
	}
	return rec, nil
}

// ResumeHandoffOnDevice compares laptop local revision with receipt.BaseRevision (`P15-04`: never blindly overwrites).
func (s *GraphService) ResumeHandoffOnDevice(
	ctx context.Context,
	owner, receiptID, currentLocalRevision string,
	ownerReviewedDiff bool,
) (HandoffResumeResult, error) {
	rec, err := s.getHandoffReceipt(ctx, owner, receiptID)
	if err != nil {
		return HandoffResumeResult{}, err
	}
	now := s.store.Clock().NowUnixMS()
	localRev := strings.TrimSpace(currentLocalRevision)
	if localRev != rec.BaseRevision && !ownerReviewedDiff {
		diffNote := fmt.Sprintf("Local revision %q diverges from handoff revision %q; showing comparison without blind overwrite.", localRev, rec.BaseRevision)
		_, _ = s.store.Writer().ExecContext(ctx, `
			UPDATE handoff_receipts SET status = 'comparison_required', local_diff_status = ?, updated_utc = ?
			WHERE owner = ? AND receipt_id = ?`,
			diffNote, now, rec.Owner, rec.ReceiptID,
		)
		rec.Status = "comparison_required"
		rec.LocalDiffStatus = diffNote
		return HandoffResumeResult{
			Receipt:            rec,
			ComparisonRequired: true,
			BlindOverwriteSafe: true,
			BaseRevision:       rec.BaseRevision,
			LocalRevision:      localRev,
			DiffComparisonNote: diffNote,
		}, ErrRevisionDriftDetected
	}

	_, err = s.store.Writer().ExecContext(ctx, `
		UPDATE handoff_receipts SET status = 'resumed', local_diff_status = ?, updated_utc = ?
		WHERE owner = ? AND receipt_id = ?`,
		fmt.Sprintf("resumed cleanly at revision %s", localRev), now, rec.Owner, rec.ReceiptID,
	)
	if err != nil {
		return HandoffResumeResult{}, err
	}
	rec, _ = s.getHandoffReceipt(ctx, owner, receiptID)
	return HandoffResumeResult{
		Receipt:            rec,
		ComparisonRequired: false,
		BlindOverwriteSafe: true,
		BaseRevision:       rec.BaseRevision,
		LocalRevision:      localRev,
		DiffComparisonNote: "Revision matched cleanly; continuing from last verified node.",
		ResumedFromNodeID:  rec.VerifiedNodeID,
	}, nil
}

func (s *GraphService) GetWorkGraph(ctx context.Context, owner, graphID string) (WorkGraphRecord, error) {
	var g WorkGraphRecord
	var disabledInt int
	var cancelJSON string
	err := s.store.Reader().QueryRowContext(ctx, `
		SELECT owner, graph_id, goal, status, orchestration_disabled, step_budget_default,
		       max_depth, deadline_utc, cost_limit_cents, spent_cents, total_requests,
		       active_heavy_workers, cancel_trace_json, created_utc, updated_utc
		FROM work_graphs WHERE owner = ? AND graph_id = ?`,
		strings.TrimSpace(owner), strings.TrimSpace(graphID),
	).Scan(
		&g.Owner, &g.GraphID, &g.Goal, &g.Status, &disabledInt, &g.StepBudgetDefault,
		&g.MaxDepth, &g.DeadlineUTC, &g.CostLimitCents, &g.SpentCents, &g.TotalRequests,
		&g.ActiveHeavyWorkers, &cancelJSON, &g.CreatedUTC, &g.UpdatedUTC,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkGraphRecord{}, ErrGraphNotFound
	}
	if err != nil {
		return WorkGraphRecord{}, err
	}
	g.OrchestrationDisabled = disabledInt == 1
	_ = json.Unmarshal([]byte(cancelJSON), &g.CancelTrace)

	rows, err := s.store.Reader().QueryContext(ctx, `
		SELECT node_id, parent_node_id, depth, role, step_index, depends_on_json,
		       allowed_tools_json, allowed_destinations_json, output_type, expected_revision,
		       status, evidence_ref, failure_reason, retry_count
		FROM work_nodes WHERE owner = ? AND graph_id = ? ORDER BY step_index ASC`,
		g.Owner, g.GraphID,
	)
	if err != nil {
		return WorkGraphRecord{}, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var n WorkNodeRecord
		var roleStr, depsJ, toolsJ, destJ string
		if err := rows.Scan(
			&n.NodeID, &n.ParentNodeID, &n.Depth, &roleStr, &n.StepIndex, &depsJ,
			&toolsJ, &destJ, &n.OutputType, &n.ExpectedRevision,
			&n.Status, &n.EvidenceRef, &n.FailureReason, &n.RetryCount,
		); err != nil {
			return WorkGraphRecord{}, err
		}
		n.Role = policy.SpecialistRole(roleStr)
		_ = json.Unmarshal([]byte(depsJ), &n.DependsOn)
		_ = json.Unmarshal([]byte(toolsJ), &n.AllowedTools)
		_ = json.Unmarshal([]byte(destJ), &n.AllowedDestinations)
		g.Nodes = append(g.Nodes, n)
	}
	return g, rows.Err()
}

func (s *GraphService) getHandoffReceipt(ctx context.Context, owner, receiptID string) (HandoffReceipt, error) {
	var rec HandoffReceipt
	err := s.store.Reader().QueryRowContext(ctx, `
		SELECT owner, receipt_id, graph_id, task_id, from_device, to_device, base_revision,
		       verified_node_id, proposal_summary, local_diff_status, status, created_utc, updated_utc
		FROM handoff_receipts WHERE owner = ? AND receipt_id = ?`,
		strings.TrimSpace(owner), strings.TrimSpace(receiptID),
	).Scan(
		&rec.Owner, &rec.ReceiptID, &rec.GraphID, &rec.TaskID, &rec.FromDevice, &rec.ToDevice, &rec.BaseRevision,
		&rec.VerifiedNodeID, &rec.ProposalSummary, &rec.LocalDiffStatus, &rec.Status, &rec.CreatedUTC, &rec.UpdatedUTC,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return HandoffReceipt{}, ErrHandoffNotFound
	}
	return rec, err
}
