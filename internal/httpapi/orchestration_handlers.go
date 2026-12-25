package httpapi

import (
	"errors"
	"net/http"

	"github.com/ajay/friday/internal/alerts"
	"github.com/ajay/friday/internal/policy"
	"github.com/ajay/friday/internal/tasks"
)

func (s *Server) handlePlanWorkGraph(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var req tasks.PlanGraphInput
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	req.Owner = owner
	g, err := s.graphs.PlanWorkGraph(r.Context(), req)
	if err != nil {
		s.writeOrchestrationErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, g)
}

func (s *Server) handleGetWorkGraph(w http.ResponseWriter, r *http.Request, owner, _ string) {
	g, err := s.graphs.GetWorkGraph(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		s.writeOrchestrationErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) handleQueueGraphStep(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var node tasks.PlanNodeInput
	if !decodeBoundedJSON(w, r, &node) {
		return
	}
	g, err := s.graphs.QueueStep(r.Context(), owner, r.PathValue("id"), node)
	if err != nil {
		if errors.Is(err, tasks.ErrBudgetDecisionRequired) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error_code": "BUDGET_DECISION_REQUIRED",
				"message":    err.Error(),
				"graph":      g,
			})
			return
		}
		s.writeOrchestrationErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) handleDispatchGraphNode(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var req struct {
		NodeID             string                    `json:"node_id"`
		ToolCheck          policy.RoleToolCheckRequest `json:"tool_check"`
		EstimatedCostCents int64                     `json:"estimated_cost_cents"`
	}
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	node, err := s.graphs.DispatchNode(r.Context(), owner, r.PathValue("id"), req.NodeID, req.ToolCheck, req.EstimatedCostCents)
	if err != nil {
		s.writeOrchestrationErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, node)
}

func (s *Server) handleCancelWorkGraph(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var req struct {
		Reason string `json:"reason"`
	}
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	g, err := s.graphs.CancelWorkGraph(r.Context(), owner, r.PathValue("id"), req.Reason)
	if err != nil {
		s.writeOrchestrationErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) handleIssueHandoff(w http.ResponseWriter, r *http.Request, owner, device string) {
	var req struct {
		GraphID        string `json:"graph_id"`
		TaskID         string `json:"task_id"`
		ToDevice       string `json:"to_device"`
		BaseRevision   string `json:"base_revision"`
		VerifiedNodeID string `json:"verified_node_id"`
		Summary        string `json:"proposal_summary"`
	}
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	rec, err := s.graphs.IssueHandoffReceipt(r.Context(), owner, req.GraphID, req.TaskID, device, req.ToDevice, req.BaseRevision, req.VerifiedNodeID, req.Summary)
	if err != nil {
		s.writeOrchestrationErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleResumeHandoff(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var req struct {
		LocalRevision     string `json:"local_revision"`
		OwnerReviewedDiff bool   `json:"owner_reviewed_diff"`
	}
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	res, err := s.graphs.ResumeHandoffOnDevice(r.Context(), owner, r.PathValue("id"), req.LocalRevision, req.OwnerReviewedDiff)
	if err != nil {
		if errors.Is(err, tasks.ErrRevisionDriftDetected) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error_code": "HANDOFF_REVISION_COMPARISON_REQUIRED",
				"message":    err.Error(),
				"handoff":    res,
			})
			return
		}
		s.writeOrchestrationErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleStartIncidentWorkflow(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var req alerts.IncidentWorkflowInput
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	req.Owner = owner
	rec, err := s.alerts.StartIncidentWorkflow(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "INCIDENT_WORKFLOW_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleReviewIncidentWorkflow(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var req struct {
		StagingTestsPassed          bool     `json:"staging_tests_passed"`
		ReviewEvidence              []string `json:"review_evidence"`
		DeployRequested             bool     `json:"deploy_requested"`
		ExplicitOwnerDeployApproval bool     `json:"explicit_owner_deploy_approval"`
	}
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	rec, err := s.alerts.VerifyIncidentPatchAndGateDeploy(
		r.Context(),
		owner,
		r.PathValue("id"),
		req.StagingTestsPassed,
		req.ReviewEvidence,
		req.DeployRequested,
		req.ExplicitOwnerDeployApproval,
	)
	if err != nil {
		status := http.StatusConflict
		code := "INCIDENT_REVIEW_BLOCKED"
		if errors.Is(err, alerts.ErrIncidentWorkflowNotFound) {
			status = http.StatusNotFound
			code = "NOT_FOUND"
		} else if errors.Is(err, alerts.ErrProductionDeployDecisionReq) {
			status = http.StatusForbidden
			code = "PRODUCTION_DECISION_REQUIRED"
		}
		writeJSON(w, status, map[string]any{
			"error_code": code,
			"message":    err.Error(),
			"workflow":   rec,
		})
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) writeOrchestrationErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tasks.ErrGraphNotFound), errors.Is(err, tasks.ErrNodeNotFound), errors.Is(err, tasks.ErrHandoffNotFound):
		writeErr(w, http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, policy.ErrToolOutsideRoleGrant), errors.Is(err, policy.ErrPermissionExpansionDenied),
		errors.Is(err, policy.ErrProductionMutationDenied), errors.Is(err, policy.ErrDestinationOutsideGrant):
		writeErr(w, http.StatusForbidden, "ROLE_GRANT_DENIED", err.Error())
	case errors.Is(err, tasks.ErrGraphCycleDetected), errors.Is(err, tasks.ErrDepthExceeded),
		errors.Is(err, tasks.ErrBudgetDecisionRequired), errors.Is(err, tasks.ErrDependenciesPending),
		errors.Is(err, tasks.ErrHeavyWorkerBusy), errors.Is(err, tasks.ErrGraphExpired):
		writeErr(w, http.StatusConflict, "GRAPH_CONSTRAINT_BLOCKED", err.Error())
	default:
		writeErr(w, http.StatusBadRequest, "INVALID_GRAPH_REQUEST", err.Error())
	}
}
