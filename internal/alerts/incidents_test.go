package alerts_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/ajay/friday/internal/alerts"
)

func TestP15_02AndReproducibleDrillStagingFailBlocksReviewAndDeniesDeploy(t *testing.T) {
	svc, _, ctx := openTestAlertsService(t, 1_798_169_400_000)

	// Start incident workflow with log line containing leaked bearer secret -> sanitized cleanly.
	wf, err := svc.StartIncidentWorkflow(ctx, alerts.IncidentWorkflowInput{
		Owner:                 "ajay",
		DedupKey:              "prod-checkout-slow",
		SourceReleaseRevision: "rel-2026-12-25",
		RawLogs: []string{
			"GET /checkout 504 latency=4210ms",
			"Authorization: Bearer sk-ant-secret-value-1234",
		},
		FailingCheck:       "TestCheckoutLatencyUnder1s",
		StagingReproPassed: true,
		ProposedRecovery:   "Add composite index on cart_items(owner, cart_id)",
		StagingPatchID:     "PATCH-STG-44",
		Severity:           "critical",
	})
	if err != nil {
		t.Fatalf("StartIncidentWorkflow: %v", err)
	}
	if wf.ProductionChanged {
		t.Fatal("incident workflow start must NEVER modify production")
	}
	for _, l := range wf.SanitizedLogs {
		if strings.Contains(l, "sk-ant-") {
			t.Fatalf("secret leaked into sanitized logs: %s", l)
		}
	}

	// P15-02: Staging tests fail -> reviewer blocks approval WITH evidence, production untouched.
	blocked, err := svc.VerifyIncidentPatchAndGateDeploy(
		ctx,
		"ajay",
		wf.IncidentID,
		false,
		[]string{"FAIL TestCheckoutLatencyUnder1s: p95=2410ms > 1000ms"},
		true,
		false,
	)
	if !errors.Is(err, alerts.ErrIncidentReviewBlocked) || !blocked.ReviewBlocked || blocked.ProductionChanged {
		t.Fatalf("expected ErrIncidentReviewBlocked with review_blocked=true & prod unchanged, got %v %+v", err, blocked)
	}

	// Reproducible Drill: Even after staging tests pass, denying deployment leaves production unchanged.
	deniedDeploy, err := svc.VerifyIncidentPatchAndGateDeploy(
		ctx,
		"ajay",
		wf.IncidentID,
		true,
		[]string{"PASS TestCheckoutLatencyUnder1s: p95=180ms"},
		true,
		false,
	)
	if !errors.Is(err, alerts.ErrProductionDeployDecisionReq) || deniedDeploy.ProductionChanged || deniedDeploy.ReviewBlocked {
		t.Fatalf("expected ErrProductionDeployDecisionReq with production_changed=false, got %v %+v", err, deniedDeploy)
	}
}
