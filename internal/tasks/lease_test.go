package tasks_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/store"
	"github.com/ajay/friday/internal/tasks"
)

func setupTaskTest(t *testing.T, policy store.BudgetPolicy) (*store.Store, *tasks.Service, *clock.FakeClock, string) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_590_000_000)
	dbPath := filepath.Join(t.TempDir(), "tasks.db")
	st, err := store.Open(ctx, dbPath, clk, policy)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.EnsureOwner(ctx, "test-owner", "Test Owner"); err != nil {
		t.Fatalf("ensure owner: %v", err)
	}
	return st, tasks.NewService(st), clk, dbPath
}

func TestP02_02_ConcurrentIdenticalSubmitsCreateSingleTaskAndInitialEvent(t *testing.T) {
	ctx := context.Background()
	st, svc, _, _ := setupTaskTest(t, store.DefaultBudgetPolicy())

	in := tasks.CreateTaskInput{
		Owner:         "test-owner",
		RequestKey:    "demo-layout-001",
		Operation:     "project.preview",
		Target:        "cloud-worker",
		Project:       "beunwrapd-fixture",
		InputRevision: "demo-r1",
		Payload:       json.RawMessage(`{"widths_px":[360,390,1440],"publish":false}`),
		TTLSeconds:    900,
	}

	var wg sync.WaitGroup
	results := make([]tasks.CreateTaskResult, 10)
	errs := make([]error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = svc.CreateTask(ctx, in)
		}(i)
	}
	wg.Wait()

	var firstID string
	var firstSeq int64
	for i := range results {
		if errs[i] != nil {
			t.Fatalf("submit %d failed: %v", i, errs[i])
		}
		if firstID == "" {
			firstID = results[i].TaskID
			firstSeq = results[i].Seq
		} else {
			if results[i].TaskID != firstID || results[i].Seq != firstSeq {
				t.Fatalf("mismatch at %d: got (%s,%d), want (%s,%d)", i, results[i].TaskID, results[i].Seq, firstID, firstSeq)
			}
		}
	}

	var taskCount, eventCount, outboxCount int
	_ = st.Reader().QueryRowContext(ctx, `SELECT count(*) FROM tasks WHERE owner = 'test-owner'`).Scan(&taskCount)
	_ = st.Reader().QueryRowContext(ctx, `SELECT count(*) FROM events WHERE owner = 'test-owner' AND kind = 'task.created'`).Scan(&eventCount)
	_ = st.Reader().QueryRowContext(ctx, `SELECT count(*) FROM outbox_deliveries WHERE owner = 'test-owner'`).Scan(&outboxCount)
	if taskCount != 1 || eventCount != 1 || outboxCount != 1 {
		t.Fatalf("expected 1 task/event/outbox, got tasks=%d events=%d outbox=%d", taskCount, eventCount, outboxCount)
	}

	// Conflicting payload with the same Idempotency-Key must fail with ErrIdempotencyConflict.
	conflictIn := in
	conflictIn.InputRevision = "demo-r2"
	_, err := svc.CreateTask(ctx, conflictIn)
	if !errors.Is(err, tasks.ErrIdempotencyConflict) {
		t.Fatalf("expected ErrIdempotencyConflict, got %v", err)
	}
}

func TestP02_03_StaleGenerationReceiptRejectedWithoutStateChange(t *testing.T) {
	ctx := context.Background()
	st, svc, clk, _ := setupTaskTest(t, store.DefaultBudgetPolicy())

	rep, err := tasks.RunPhase2Drill(ctx, st, clk, "drill-owner")
	if err != nil {
		t.Fatalf("phase 2 drill failed: %v", err)
	}
	if rep.TasksCreated != 1 || rep.InitialEventsCreated != 1 || !rep.StaleGen1ReceiptRejected || !rep.Gen2ReceiptSucceeded {
		t.Fatalf("unexpected drill report: %+v", rep)
	}

	// Also verify expired lease (without gen 2 reclaim) cannot submit a late receipt.
	res, err := svc.CreateTask(ctx, tasks.CreateTaskInput{
		Owner:         "test-owner",
		RequestKey:    "late-worker-001",
		Operation:     "fixture.echo",
		Target:        "cloud-worker",
		InputRevision: "r1",
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	claim, err := svc.ClaimNextStep(ctx, tasks.ClaimInput{Owner: "test-owner", Worker: "w1", LeaseSeconds: 60})
	if err != nil {
		t.Fatalf("claim: %v", err)
	}

	// Renew at 20s succeeds and extends lease by 60s.
	clk.AdvanceMS(20_000)
	if _, err := svc.RenewStep(ctx, tasks.RenewInput{
		Owner:      "test-owner",
		TaskID:     claim.TaskID,
		Step:       claim.Step,
		Worker:     "w1",
		Generation: claim.Generation,
	}); err != nil {
		t.Fatalf("renew at 20s failed: %v", err)
	}

	// Advance past renewed 60s lease -> late receipt must fail and task stays running (not succeeded).
	clk.AdvanceMS(61_000)
	err = svc.SubmitReceipt(ctx, tasks.ReceiptInput{
		Owner:        "test-owner",
		TaskID:       claim.TaskID,
		Step:         claim.Step,
		Worker:       "w1",
		Generation:   claim.Generation,
		OperationKey: claim.OperationKey,
		Outcome:      "verified",
		ReceiptText:  "expired-late",
	})
	if !errors.Is(err, tasks.ErrStaleLease) {
		t.Fatalf("expected ErrStaleLease on expired lease, got %v", err)
	}
	view, err := svc.GetTask(ctx, "test-owner", res.TaskID)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	if view.State != "running" || view.Steps[0].Receipt != "" {
		t.Fatalf("expected task to stay running with empty receipt, got state=%s receipt=%q", view.State, view.Steps[0].Receipt)
	}
}

func TestPersistenceAcrossRestartAndNoConfirmedReplay(t *testing.T) {
	ctx := context.Background()
	st1, svc1, clk, dbPath := setupTaskTest(t, store.DefaultBudgetPolicy())

	created, err := svc1.CreateTask(ctx, tasks.CreateTaskInput{
		Owner:         "test-owner",
		RequestKey:    "restart-persist-1",
		Operation:     "project.preview",
		Target:        "cloud-worker",
		InputRevision: "r1",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	claim, err := svc1.ClaimNextStep(ctx, tasks.ClaimInput{Owner: "test-owner", Worker: "w1", LeaseSeconds: 60})
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := svc1.SubmitReceipt(ctx, tasks.ReceiptInput{
		Owner:        "test-owner",
		TaskID:       claim.TaskID,
		Step:         claim.Step,
		Worker:       "w1",
		Generation:   claim.Generation,
		OperationKey: claim.OperationKey,
		Outcome:      "verified",
		ReceiptText:  "confirmed-external",
	}); err != nil {
		t.Fatalf("receipt: %v", err)
	}
	_ = st1.Close()

	// Reopen DB on simulated service restart; confirmed task must persist and must NOT be re-claimed.
	st2, err := store.Open(ctx, dbPath, clk, store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = st2.Close() }()
	svc2 := tasks.NewService(st2)

	view, err := svc2.GetTask(ctx, "test-owner", created.TaskID)
	if err != nil {
		t.Fatalf("get task after restart: %v", err)
	}
	if view.State != "succeeded" || view.Steps[0].Receipt != "confirmed-external" {
		t.Fatalf("expected persisted succeeded state after restart, got %+v", view)
	}

	_, err = svc2.ClaimNextStep(ctx, tasks.ClaimInput{Owner: "test-owner", Worker: "w2"})
	if !errors.Is(err, tasks.ErrNoRunnableStep) {
		t.Fatalf("confirmed operation must not replay after restart, got err=%v", err)
	}
}

func TestUncertainReconciliationAndStoragePressureRefusal(t *testing.T) {
	ctx := context.Background()
	_, svc, _, _ := setupTaskTest(t, store.DefaultBudgetPolicy())

	created, err := svc.CreateTask(ctx, tasks.CreateTaskInput{
		Owner:         "test-owner",
		RequestKey:    "uncertain-1",
		Operation:     "project.preview",
		Target:        "cloud-worker",
		InputRevision: "r1",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	claim, err := svc.ClaimNextStep(ctx, tasks.ClaimInput{Owner: "test-owner", Worker: "w1"})
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := svc.SubmitReceipt(ctx, tasks.ReceiptInput{
		Owner:        "test-owner",
		TaskID:       claim.TaskID,
		Step:         claim.Step,
		Worker:       "w1",
		Generation:   claim.Generation,
		OperationKey: claim.OperationKey,
		Outcome:      "uncertain",
		ReceiptText:  "network-timeout-after-submit",
	}); err != nil {
		t.Fatalf("submit uncertain: %v", err)
	}

	// Uncertain step must NOT be silently re-claimed; must reconcile via destination check first.
	if _, err := svc.ClaimNextStep(ctx, tasks.ClaimInput{Owner: "test-owner", Worker: "w2"}); !errors.Is(err, tasks.ErrNoRunnableStep) {
		t.Fatalf("uncertain step must not silently retry, got %v", err)
	}

	if err := svc.ReconcileUncertainStep(ctx, tasks.ReconcileInput{
		Owner:       "test-owner",
		TaskID:      created.TaskID,
		Step:        claim.Step,
		Destination: "dest-ref-789",
		FinalResult: "verified",
		ReceiptText: "verified-via-destination",
	}); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	view, _ := svc.GetTask(ctx, "test-owner", created.TaskID)
	if view.State != "succeeded" {
		t.Fatalf("expected succeeded after reconciliation, got %s", view.State)
	}

	// Verify 95% disk pressure refuses new task writes instead of falsely reporting saved.
	_, fullSvc, _, _ := setupTaskTest(t, store.BudgetPolicy{
		DBBudgetBytes: 1024, // 1 KiB artificial cap so fresh DB immediately hits >= 95%
		WALAlertBytes: 1024,
	})
	_, err = fullSvc.CreateTask(ctx, tasks.CreateTaskInput{
		Owner:         "test-owner",
		RequestKey:    "disk-full-1",
		Operation:     "task.noop",
		Target:        "cloud-worker",
		InputRevision: "r1",
	})
	if !errors.Is(err, tasks.ErrStorageFull) {
		t.Fatalf("expected ErrStorageFull when >=95%% budget reached, got %v", err)
	}
}
