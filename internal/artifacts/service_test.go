package artifacts_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ajay/friday/internal/artifacts"
	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/store"
	"github.com/ajay/friday/internal/tasks"
)

func setupArtifactsTest(t *testing.T) (*store.Store, *artifacts.Service, *tasks.Service, *clock.FakeClock) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_590_000_000)
	dbPath := filepath.Join(t.TempDir(), "friday.db")
	st, err := store.Open(ctx, dbPath, clk, store.DefaultBudgetPolicy())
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
	blobDir := filepath.Join(t.TempDir(), "blobs")
	return st, artifacts.NewService(st, blobDir), tasks.NewService(st), clk
}

func TestArtifactsCreateCompleteReadListAndExpire(t *testing.T) {
	ctx := context.Background()
	_, svc, taskSvc, clk := setupArtifactsTest(t)

	taskRes, err := taskSvc.CreateTask(ctx, tasks.CreateTaskInput{
		Owner:         "test-owner",
		RequestKey:    "art-task-1",
		Operation:     "browser.layout_check",
		Target:        "cloud-worker",
		Project:       "checkout-preview",
		InputRevision: "r1",
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	payload := []byte("<html><body>fixed preview</body></html>")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	rec, err := svc.CreateArtifact(ctx, artifacts.CreateArtifactInput{
		Owner:       "test-owner",
		TaskID:      taskRes.TaskID,
		MediaClass:  "SHARED",
		MimeType:    "text/html",
		SizeBytes:   int64(len(payload)),
		Audience:    "owner",
		Revision:    "r1",
		TTLSeconds:  120,
		SummaryJSON: `{"overflow_px":0}`,
	})
	if err != nil {
		t.Fatalf("CreateArtifact: %v", err)
	}
	if rec.Available {
		t.Fatalf("expected newly created artifact to be unavailable until complete")
	}

	if _, err := svc.CompleteArtifact(ctx, "test-owner", rec.ArtifactID, "deadbeef", "", payload); !errors.Is(err, artifacts.ErrDigestMismatch) {
		t.Fatalf("expected ErrDigestMismatch on bad hash, got %v", err)
	}
	if _, err := svc.CompleteArtifact(ctx, "test-owner", rec.ArtifactID, "", "", []byte("short")); !errors.Is(err, artifacts.ErrDigestMismatch) {
		t.Fatalf("expected ErrDigestMismatch on bad length, got %v", err)
	}

	done, err := svc.CompleteArtifact(ctx, "test-owner", rec.ArtifactID, hexSum, `{"overflow_px":0,"verified":true}`, payload)
	if err != nil {
		t.Fatalf("CompleteArtifact: %v", err)
	}
	if !done.Available || done.SHA256 != hexSum {
		t.Fatalf("unexpected completed record: %+v", done)
	}

	// Idempotent retry of completion must succeed without duplicating or failing.
	doneRetry, err := svc.CompleteArtifact(ctx, "test-owner", rec.ArtifactID, hexSum, "", payload)
	if err != nil || !doneRetry.Available {
		t.Fatalf("idempotent CompleteArtifact retry failed: %v, %+v", err, doneRetry)
	}

	listed, err := svc.ListArtifacts(ctx, "test-owner", taskRes.TaskID)
	if err != nil || len(listed) != 1 || !listed[0].Available {
		t.Fatalf("ListArtifacts unexpected: err=%v list=%+v", err, listed)
	}

	gotRec, gotBytes, err := svc.ReadArtifactContent(ctx, "test-owner", rec.ArtifactID)
	if err != nil || string(gotBytes) != string(payload) || gotRec.MimeType != "text/html" {
		t.Fatalf("ReadArtifactContent failed: err=%v rec=%+v bytes=%q", err, gotRec, string(gotBytes))
	}

	clk.AdvanceMS(130_000)
	expiredCount, err := svc.ExpireExpired(ctx)
	if err != nil || expiredCount != 1 {
		t.Fatalf("ExpireExpired expected 1, got count=%d err=%v", expiredCount, err)
	}
	if _, _, err := svc.ReadArtifactContent(ctx, "test-owner", rec.ArtifactID); !errors.Is(err, artifacts.ErrArtifactNotFound) {
		t.Fatalf("expected ErrArtifactNotFound after expiry, got %v", err)
	}
}

func TestArtifactsLocalOnlyDenied(t *testing.T) {
	ctx := context.Background()
	_, svc, _, _ := setupArtifactsTest(t)

	_, err := svc.CreateArtifact(ctx, artifacts.CreateArtifactInput{
		Owner:      "test-owner",
		TaskID:     "TSK-local",
		MediaClass: "LOCAL_ONLY",
		MimeType:   "text/plain",
		SizeBytes:  10,
		Audience:   "owner",
		Revision:   "r1",
	})
	if !errors.Is(err, artifacts.ErrLocalOnlyDenied) {
		t.Fatalf("expected ErrLocalOnlyDenied, got %v", err)
	}
}
