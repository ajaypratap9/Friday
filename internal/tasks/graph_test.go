package tasks_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/policy"
	"github.com/ajay/friday/internal/store"
	"github.com/ajay/friday/internal/tasks"
)

func openTestGraphService(t *testing.T) (*tasks.GraphService, *clock.FakeClock, context.Context) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_602_000_000)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "graph.db"), clk, store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.EnsureOwner(ctx, "ajay", "Ajay"); err != nil {
		t.Fatalf("ensure owner: %v", err)
	}
	return tasks.NewGraphService(st), clk, ctx
}

func TestP15_01And03WorkGraphCycleDepthBudgetExhaustionAndCancel(t *testing.T) {
	svc, _, ctx := openTestGraphService(t)

	// Cycle detection rejects circular graphs cleanly BEFORE any dispatch.
	if _, err := svc.PlanWorkGraph(ctx, tasks.PlanGraphInput{
		Owner: "ajay",
		Goal:  "Circular test",
		Nodes: []tasks.PlanNodeInput{
			{NodeID: "A", Depth: 0, Role: policy.SpecialistResearch, DependsOn: []string{"B"}, OutputType: "cited_findings"},
			{NodeID: "B", Depth: 1, Role: policy.SpecialistDeveloper, DependsOn: []string{"A"}, OutputType: "patch_and_tests"},
		},
	}); !errors.Is(err, tasks.ErrGraphCycleDetected) {
		t.Fatalf("expected ErrGraphCycleDetected, got %v", err)
	}

	// Build valid 8-step graph matching default budget.
	var eightNodes []tasks.PlanNodeInput
	for i := 1; i <= 8; i++ {
		node := tasks.PlanNodeInput{
			NodeID:              "N" + string(rune('0'+i)),
			Depth:               1,
			Role:                policy.SpecialistDeveloper,
			AllowedTools:        []string{"tests.run_staging"},
			AllowedDestinations: []string{"/tmp/staging"},
			OutputType:          "patch_and_tests",
		}
		if i > 1 {
			node.DependsOn = []string{"N" + string(rune('0'+i-1))}
		}
		eightNodes = append(eightNodes, node)
	}
	g, err := svc.PlanWorkGraph(ctx, tasks.PlanGraphInput{
		Owner: "ajay",
		Goal:  "Investigate staging latency and patch",
		Nodes: eightNodes,
	})
	if err != nil {
		t.Fatalf("PlanWorkGraph: %v", err)
	}

	// P15-03: Queuing 9th step beyond default budget MUST pause graph for owner budget decision.
	pausedGraph, err := svc.QueueStep(ctx, "ajay", g.GraphID, tasks.PlanNodeInput{
		NodeID:     "N9",
		Depth:      1,
		Role:       policy.SpecialistReviewer,
		OutputType: "independent_verdict",
	})
	if !errors.Is(err, tasks.ErrBudgetDecisionRequired) || pausedGraph.Status != "paused_budget" {
		t.Fatalf("expected ErrBudgetDecisionRequired & paused_budget, got %v status=%s", err, pausedGraph.Status)
	}

	// Extending budget explicitly resumes graph cleanly; verify P15-01 out-of-grant tool blocked.
	if _, err := svc.ApproveBudgetExtension(ctx, "ajay", g.GraphID, 2, 100); err != nil {
		t.Fatalf("ApproveBudgetExtension: %v", err)
	}
	if _, err := svc.DispatchNode(ctx, "ajay", g.GraphID, "N1", policy.RoleToolCheckRequest{
		RequestedTool:     "system.diagnostics", // Outside developer N1 grant
		TargetDestination: "/tmp/staging",
	}, 25); !errors.Is(err, policy.ErrToolOutsideRoleGrant) {
		t.Fatalf("expected ErrToolOutsideRoleGrant on dispatch, got %v", err)
	}

	// Dispatch N1 legitimately, verify N1, then cancel remaining nodes cleanly.
	if _, err := svc.DispatchNode(ctx, "ajay", g.GraphID, "N1", policy.RoleToolCheckRequest{
		RequestedTool:     "tests.run_staging",
		TargetDestination: "/tmp/staging/app",
	}, 25); err != nil {
		t.Fatalf("DispatchNode N1: %v", err)
	}
	if _, err := svc.CompleteNodeVerification(ctx, "ajay", g.GraphID, "N1", true, "EVD-N1", "staging repro captured"); err != nil {
		t.Fatalf("CompleteNodeVerification N1: %v", err)
	}
	cancelled, err := svc.CancelWorkGraph(ctx, "ajay", g.GraphID, "owner_stopped")
	if err != nil || cancelled.Status != "cancelled" || len(cancelled.CancelTrace) == 0 {
		t.Fatalf("CancelWorkGraph failed: %v %+v", err, cancelled)
	}
}

func TestP15_04PhoneToLaptopHandoffDetectsRevisionDriftWithoutBlindOverwrite(t *testing.T) {
	svc, _, ctx := openTestGraphService(t)
	receipt, err := svc.IssueHandoffReceipt(ctx, "ajay", "", "TSK-STG-1", "oneplus-cph2613", "linux-laptop", "rev-abc100", "N2", "Staging patch ready for review")
	if err != nil {
		t.Fatalf("IssueHandoffReceipt: %v", err)
	}

	// P15-04: Laptop revision changed locally -> comparison displayed with NO blind overwrite.
	driftRes, err := svc.ResumeHandoffOnDevice(ctx, "ajay", receipt.ReceiptID, "rev-local-dirty-205", false)
	if !errors.Is(err, tasks.ErrRevisionDriftDetected) || !driftRes.ComparisonRequired || !driftRes.BlindOverwriteSafe {
		t.Fatalf("expected ErrRevisionDriftDetected with safe comparison, got %v %+v", err, driftRes)
	}

	// After owner explicitly acknowledges diff comparison, handoff resumes cleanly at N2.
	okRes, err := svc.ResumeHandoffOnDevice(ctx, "ajay", receipt.ReceiptID, "rev-local-dirty-205", true)
	if err != nil || okRes.ComparisonRequired || okRes.ResumedFromNodeID != "N2" {
		t.Fatalf("expected resumed handoff after explicit review, got %v %+v", err, okRes)
	}
}
