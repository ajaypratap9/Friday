package release_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ajay/friday/internal/alerts"
	"github.com/ajay/friday/internal/auth"
	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/httpapi"
	"github.com/ajay/friday/internal/policy"
	"github.com/ajay/friday/internal/recipes"
	"github.com/ajay/friday/internal/store"
	"github.com/ajay/friday/internal/tasks"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func TestP16_01OptionalImageAIOffBootAndNoCredentialBundling(t *testing.T) {
	root := repoRoot(t)
	script := filepath.Join(root, "packaging", "image", "verify-ai-off-boot.sh")
	out, err := exec.Command("bash", script).CombinedOutput()
	if err != nil {
		t.Fatalf("verify-ai-off-boot.sh failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "IMAGE_OVERLAY_AND_AI_OFF_CHECKS_PASSED=1") {
		t.Fatalf("unexpected verify-ai-off-boot output: %s", string(out))
	}

	unitRaw, err := os.ReadFile(filepath.Join(root, "packaging", "linux", "friday-user.service"))
	if err != nil {
		t.Fatalf("read systemd user unit: %v", err)
	}
	unit := string(unitRaw)
	if strings.Contains(unit, "network-online.target") {
		t.Fatal("user service must not block login on network-online.target")
	}
	if !strings.Contains(unit, "ConditionPathExists=!/etc/friday/ai-disabled") {
		t.Fatal("user service must support AI-off condition path")
	}
}

func TestP16_02DisconnectedRestoreNeutralizesLeasesOutboxGrantsSchedulesGraphsAndCalls(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_605_000_000)
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "live.db")
	backupPath := filepath.Join(dir, "snapshot.db")
	restoredPath := filepath.Join(dir, "restored.db")

	st, err := store.Open(ctx, srcPath, clk, store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatalf("open src db: %v", err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.EnsureOwner(ctx, "ajay", "Ajay"); err != nil {
		t.Fatalf("ensure owner: %v", err)
	}

	taskSvc := tasks.NewService(st)
	if _, err := taskSvc.CreateTask(ctx, tasks.CreateTaskInput{
		Owner:         "ajay",
		RequestKey:    "rk-rec-1",
		Operation:     "project.preview",
		Target:        "sample.txt",
		Project:       "friday",
		InputRevision: "rev-1",
		StepName:      "step-1",
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	claimedStep, err := taskSvc.ClaimNextStep(ctx, tasks.ClaimInput{
		Owner:        "ajay",
		Worker:       "worker-old",
		LeaseSeconds: 60,
	})
	if err != nil || claimedStep == nil {
		t.Fatalf("ClaimNextStep: %v", err)
	}

	// Seed paired device, unused grant, and claimed call invite cleanly.
	if _, err := st.Writer().ExecContext(ctx, `
		INSERT INTO devices(owner, device, epoch, mode, display_name, platform, last_seen_utc)
		VALUES ('ajay', 'linux-1', 1, 'remote_ready', 'Laptop', 'linux', ?)`,
		clk.NowUnixMS(),
	); err != nil {
		t.Fatalf("seed device: %v", err)
	}
	if _, err := st.Writer().ExecContext(ctx, `
		INSERT INTO grants(owner, grant_id, device, scope, target, action_digest, bound_revision, single_use, used, expires_utc)
		VALUES ('ajay', 'GR-REC-1', 'linux-1', 'workspace', '/tmp/a', 'act-dig', 'rev-1', 1, 0, ?)`,
		clk.NowUnixMS()+60_000,
	); err != nil {
		t.Fatalf("seed grant: %v", err)
	}
	if _, err := st.Writer().ExecContext(ctx, `
		INSERT INTO calls(owner, call_id, expires, claimed_by, state)
		VALUES ('ajay', 'CAL-REC-1', ?, 'linux-1', 'claimed')`,
		clk.NowUnixMS()+30_000,
	); err != nil {
		t.Fatalf("seed call: %v", err)
	}

	// Add scheduled Phase 14 recipe & active Phase 15 graph + incident workflow.
	recSvc := recipes.NewService(st)
	axe, err := recSvc.CompileAxeAnimationRecipe(ctx, recipes.AxeAnimationInput{
		Owner:            "ajay",
		SampleClipPath:   "/tmp/clip.mp4",
		AllowedOutputDir: "/tmp/out",
		DurationMs:       5000,
	})
	if err != nil {
		t.Fatalf("compile axe: %v", err)
	}
	if _, err := recSvc.DryRun(ctx, "ajay", axe.RecipeID, recipes.DryRunInput{
		SampleInputsPresent: true,
		OutputDir:           "/tmp/out",
		ObservedLocators:    []string{"probe.clip.duration", "axe.caption.preview"},
	}); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	approvedAxe, err := recSvc.ReviewAndApproveRecipe(ctx, "ajay", axe.RecipeID, axe.ReviewDigest)
	if err != nil {
		t.Fatalf("approve axe: %v", err)
	}
	if _, err := recSvc.ScheduleRecipe(ctx, "ajay", approvedAxe.RecipeID, approvedAxe.Version); err != nil {
		t.Fatalf("schedule axe: %v", err)
	}

	gSvc := tasks.NewGraphService(st)
	g, err := gSvc.PlanWorkGraph(ctx, tasks.PlanGraphInput{
		Owner: "ajay",
		Goal:  "Staging triage",
		Nodes: []tasks.PlanNodeInput{{
			NodeID:       "N1",
			Depth:        1,
			Role:         policy.SpecialistSystem,
			AllowedTools: []string{"system.diagnostics"},
			OutputType:   "local_diagnostics",
		}},
	})
	if err != nil {
		t.Fatalf("plan graph: %v", err)
	}

	aSvc := alerts.NewService(st)
	wf, err := aSvc.StartIncidentWorkflow(ctx, alerts.IncidentWorkflowInput{
		Owner:                 "ajay",
		DedupKey:              "restore-inc-1",
		SourceReleaseRevision: "rev-9",
		FailingCheck:          "TestRestore",
		ProposedRecovery:      "Check metrics",
		Severity:              "warning",
	})
	if err != nil {
		t.Fatalf("start incident workflow: %v", err)
	}

	if err := st.BackupTo(ctx, backupPath); err != nil {
		t.Fatalf("BackupTo: %v", err)
	}
	_ = st.Close()

	// Isolated restore verification (R22, P16-02).
	clk.AdvanceMS(5_000)
	rep, err := store.RestoreAndVerify(ctx, backupPath, restoredPath, clk)
	if err != nil {
		t.Fatalf("RestoreAndVerify: %v", err)
	}
	if !rep.IntegrityCheckOK || !rep.ForeignKeyCheckOK ||
		rep.LeasesInvalidated != 1 || rep.OutboxCancelled < 1 ||
		rep.GrantsRevoked != 1 || rep.SchedulesDisabled != 1 ||
		rep.GraphsDisabled != 1 || rep.CallsExpired != 1 {
		t.Fatalf("unexpected restore report counts: %+v", rep)
	}

	// Open restored store and confirm old receipts, scheduled recipes, and graphs CANNOT execute.
	rst, err := store.Open(ctx, restoredPath, clk, store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatalf("open restored db: %v", err)
	}
	defer func() { _ = rst.Close() }()

	rstTasks := tasks.NewService(rst)
	if err := rstTasks.SubmitReceipt(ctx, tasks.ReceiptInput{
		Owner:        "ajay",
		TaskID:       claimedStep.TaskID,
		Step:         claimedStep.Step,
		Worker:       "worker-old",
		Generation:   claimedStep.Generation,
		OperationKey: claimedStep.OperationKey,
		Outcome:      "verified",
		ReceiptText:  "replayed-old-receipt",
		OutcomeJSON:  json.RawMessage(`{"ok":true}`),
	}); !errors.Is(err, tasks.ErrStaleLease) {
		t.Fatalf("P16-02 violation: stale generation 1 receipt committed on restored DB! got err=%v", err)
	}

	rstRec := recipes.NewService(rst)
	if _, err := rstRec.ExecuteRecipe(ctx, "ajay", recipes.ExecuteRecipeInput{
		RecipeID:        approvedAxe.RecipeID,
		ExpectedGrant:   approvedAxe.ApprovedGrantDigest,
		TargetOutputDir: "/tmp/out",
	}); !errors.Is(err, recipes.ErrFreshReviewRequired) {
		t.Fatalf("R22 violation: scheduled recipe ran after restore! got err=%v", err)
	}

	rstGraph := tasks.NewGraphService(rst)
	if _, err := rstGraph.DispatchNode(ctx, "ajay", g.GraphID, "N1", policy.RoleToolCheckRequest{
		RequestedTool: "system.diagnostics",
	}, 10); !errors.Is(err, tasks.ErrOrchestrationDisabled) {
		t.Fatalf("R22 violation: work graph dispatched after restore! got err=%v", err)
	}

	// Pending incident workflow remains inspectable for owner reconciliation.
	rstAlerts := alerts.NewService(rst)
	reconcileWf, err := rstAlerts.GetIncidentWorkflow(ctx, "ajay", wf.IncidentID)
	if err != nil || reconcileWf.DedupKey != "restore-inc-1" {
		t.Fatalf("expected incident workflow preserved for reconciliation: %+v err=%v", reconcileWf, err)
	}
}

func TestP16_03VpsBurstAndHotHistoryMeetsTargets(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_610_000_000)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "stress.db"), clk, store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatalf("open stress db: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	authSvc := auth.NewService(st)
	_ = st.EnsureOwner(ctx, "ajay", "Ajay")
	srv := httpapi.NewServer(st, auth.DeviceSessionAuthenticator{
		Service: authSvc,
		DevFallback: httpapi.DevTokenAuthenticator{
			Owner:  "ajay",
			Device: "stress-dev",
			Token:  "stress-tok",
		},
	}, nil)

	// Seed 250 historical messages to simulate hot history before 10-client synthetic burst.
	for i := 0; i < 250; i++ {
		rec := httptest.NewRecorder()
		body := fmt.Sprintf(`{"thread_id":"thr-hot","client_id":"seed-%d","body":"History item %d"}`, i, i)
		req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer stress-tok")
		req.Header.Set("Content-Type", "application/json")
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("seed message %d failed: %d %s", i, rec.Code, rec.Body.String())
		}
	}

	// 10-client burst (20 requests each: 10 messages + 10 snapshot reads) + stop latency probe.
	var wg sync.WaitGroup
	errCh := make(chan error, 10)
	for c := 0; c < 10; c++ {
		wg.Add(1)
		go func(cid int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				payload := fmt.Sprintf(`{"thread_id":"thr-hot","client_id":"burst-%d-%d","body":"Burst msg %d-%d"}`, cid, j, cid, j)
				req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(payload))
				req.Header.Set("Authorization", "Bearer stress-tok")
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				srv.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
					errCh <- fmt.Errorf("client %d msg %d status=%d", cid, j, rec.Code)
					return
				}

				snapReq := httptest.NewRequest(http.MethodGet, "/v1/snapshot", nil)
				snapReq.Header.Set("Authorization", "Bearer stress-tok")
				snapRec := httptest.NewRecorder()
				srv.ServeHTTP(snapRec, snapReq)
				if snapRec.Code != http.StatusOK {
					errCh <- fmt.Errorf("client %d snapshot status=%d", cid, snapRec.Code)
					return
				}
			}
		}(c)
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatalf("burst error: %v", e)
	}

	// Measure stop cancellation latency on a queued task cleanly.
	createRec := httptest.NewRecorder()
	createReq := httptest.NewRequest(http.MethodPost, "/v1/tasks", bytes.NewReader([]byte(`{"operation":"task.noop","target":"sample.txt","revision":"rev-1"}`)))
	createReq.Header.Set("Authorization", "Bearer stress-tok")
	createReq.Header.Set("Content-Type", "application/json")
	createReq.Header.Set("Idempotency-Key", "stress-stop-task")
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated && createRec.Code != http.StatusAccepted && createRec.Code != http.StatusOK {
		t.Fatalf("create task failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		TaskID string `json:"task_id"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)

	stopStart := time.Now()
	cancelRec := httptest.NewRecorder()
	cancelReq := httptest.NewRequest(http.MethodPost, "/v1/tasks/"+created.TaskID+"/cancel", bytes.NewReader([]byte(`{"reason":"p16_stop_latency_probe"}`)))
	cancelReq.Header.Set("Authorization", "Bearer stress-tok")
	cancelReq.Header.Set("Content-Type", "application/json")
	srv.ServeHTTP(cancelRec, cancelReq)
	stopLatency := time.Since(stopStart)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("cancel task failed: %d %s", cancelRec.Code, cancelRec.Body.String())
	}
	if stopLatency > 2*time.Second {
		t.Fatalf("stop latency exceeded 2s budget: %v", stopLatency)
	}

	metrics, err := st.Metrics(ctx)
	if err != nil {
		t.Fatalf("Metrics: %v", err)
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	heapMiB := float64(mem.HeapAlloc) / (1024 * 1024)
	if metrics.TotalBytes >= 96*1024*1024 {
		t.Fatalf("SQLite burst total bytes %d exceeded 96 MiB target", metrics.TotalBytes)
	}
	if heapMiB >= 192.0 {
		t.Fatalf("Go heap %.2f MiB exceeded 192 MiB burst target", heapMiB)
	}
	t.Logf("P16-03 metrics: total_db_bytes=%d heap_mib=%.2f stop_latency=%v", metrics.TotalBytes, heapMiB, stopLatency)
}

func TestP16_04CleanPackageInstallAndUninstallPreservesOrPurgesOwnerData(t *testing.T) {
	root := repoRoot(t)
	destDir := filepath.Join(t.TempDir(), "pkgroot")

	installCmd := exec.Command("bash", filepath.Join(root, "packaging", "linux", "install.sh"), "--destdir", destDir)
	if out, err := installCmd.CombinedOutput(); err != nil {
		t.Fatalf("install.sh failed: %v\n%s", err, string(out))
	}
	for _, rel := range []string{
		"bin/friday-linux",
		"bin/friday-panel",
		"share/applications/friday-assistant.desktop",
		"lib/systemd/user/friday-user.service",
		"etc/friday/ai-mode.env",
	} {
		if _, err := os.Stat(filepath.Join(destDir, rel)); err != nil {
			t.Fatalf("expected installed file %s: %v", rel, err)
		}
	}

	// Owner creates personal data file in share/friday-data; default uninstall MUST preserve it.
	ownerDataFile := filepath.Join(destDir, "share", "friday-data", "owner-notes.txt")
	if err := os.WriteFile(ownerDataFile, []byte("keep-owner-data"), 0o600); err != nil {
		t.Fatalf("write owner data: %v", err)
	}

	uninstRetain := exec.Command("bash", filepath.Join(root, "packaging", "linux", "uninstall.sh"), "--destdir", destDir)
	if out, err := uninstRetain.CombinedOutput(); err != nil {
		t.Fatalf("uninstall.sh retain failed: %v\n%s", err, string(out))
	}
	if _, err := os.Stat(filepath.Join(destDir, "bin", "friday-linux")); !os.IsNotExist(err) {
		t.Fatal("expected binary removed on uninstall")
	}
	if _, err := os.Stat(ownerDataFile); err != nil {
		t.Fatalf("P16-04 violation: default uninstall removed owner data: %v", err)
	}

	// Explicit --purge-data removes owner data directory cleanly on request.
	uninstPurge := exec.Command("bash", filepath.Join(root, "packaging", "linux", "uninstall.sh"), "--destdir", destDir, "--purge-data")
	if out, err := uninstPurge.CombinedOutput(); err != nil {
		t.Fatalf("uninstall.sh purge failed: %v\n%s", err, string(out))
	}
	if _, err := os.Stat(ownerDataFile); !os.IsNotExist(err) {
		t.Fatal("expected owner data removed when --purge-data specified")
	}
}
