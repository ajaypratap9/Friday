package tasks_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ajay/friday/internal/store"
	"github.com/ajay/friday/internal/tasks"
)

func TestBrowserTakeoverLifecycleAndListTasks(t *testing.T) {
	ctx := context.Background()
	_, svc, _, _ := setupTaskTest(t, store.DefaultBudgetPolicy())

	created, err := svc.CreateTask(ctx, tasks.CreateTaskInput{
		Owner:         "test-owner",
		RequestKey:    "p09-takeover-1",
		Operation:     "browser.session",
		Target:        "cloud-worker",
		Project:       "checkout-preview",
		InputRevision: "r1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	listed, err := svc.ListTasks(ctx, "test-owner", 10)
	if err != nil || len(listed) != 1 || listed[0].TaskID != created.TaskID {
		t.Fatalf("ListTasks unexpected: err=%v listed=%+v", err, listed)
	}

	paused, err := svc.PauseForTakeover(ctx, "test-owner", created.TaskID, "http://127.0.0.1:4173/login")
	if err != nil {
		t.Fatalf("PauseForTakeover: %v", err)
	}
	if paused.State != "takeover_paused" || !paused.SnapshotSuspended || paused.ActionToken != "" || paused.Generation != 1 {
		t.Fatalf("unexpected paused state: %+v", paused)
	}

	resumed, err := svc.ResumeFromTakeover(ctx, "test-owner", created.TaskID, "")
	if err != nil {
		t.Fatalf("ResumeFromTakeover: %v", err)
	}
	if resumed.State != "resumed" || resumed.SnapshotSuspended || resumed.ActionToken == "" || resumed.Generation != 2 || resumed.OriginURL != "http://127.0.0.1:4173/login" {
		t.Fatalf("unexpected resumed state: %+v", resumed)
	}

	stopped, err := svc.StopTakeoverSession(ctx, "test-owner", created.TaskID)
	if err != nil {
		t.Fatalf("StopTakeoverSession: %v", err)
	}
	if stopped.State != "stopped" || !stopped.SnapshotSuspended || stopped.ActionToken != "" || stopped.Generation != 3 {
		t.Fatalf("unexpected stopped state: %+v", stopped)
	}

	view, err := svc.GetTask(ctx, "test-owner", created.TaskID)
	if err != nil || view.State != "cancelled" {
		t.Fatalf("expected cancelled task after StopTakeoverSession, got err=%v state=%q", err, view.State)
	}
}

func TestWaitingNoWorkerClaimAndTransitionToRunning(t *testing.T) {
	ctx := context.Background()
	_, svc, _, _ := setupTaskTest(t, store.DefaultBudgetPolicy())

	created, err := svc.CreateTask(ctx, tasks.CreateTaskInput{
		Owner:         "test-owner",
		RequestKey:    "p09-no-worker-1",
		Operation:     "browser.layout_check",
		Target:        "cloud-worker",
		Project:       "checkout-preview",
		InputRevision: "r1",
		InitialState:  "waiting_device",
		InitialReason: "NO_WORKER",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if created.State != "waiting_device" || created.Reason != "NO_WORKER" {
		t.Fatalf("expected waiting_device/NO_WORKER, got %+v", created)
	}

	if _, err := svc.ClaimNextStep(ctx, tasks.ClaimInput{Worker: "mac-companion"}); !errors.Is(err, tasks.ErrNoRunnableStep) {
		t.Fatalf("expected non-cloud worker NOT to claim cloud-worker task, got %v", err)
	}

	claimed, err := svc.ClaimNextStep(ctx, tasks.ClaimInput{Worker: "cloud-worker-1"})
	if err != nil {
		t.Fatalf("ClaimNextStep by cloud-worker-1 failed: %v", err)
	}
	if claimed.TaskID != created.TaskID || claimed.Operation != "browser.layout_check" {
		t.Fatalf("unexpected claimed step: %+v", claimed)
	}

	view, err := svc.GetTask(ctx, "test-owner", created.TaskID)
	if err != nil || view.State != "running" || view.Reason != "" {
		t.Fatalf("expected running task with cleared reason, got err=%v view=%+v", err, view)
	}
}
