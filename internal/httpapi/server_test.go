package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/httpapi"
	"github.com/ajay/friday/internal/store"
	"github.com/ajay/friday/internal/tasks"
)

func setupHTTPTest(t *testing.T) (*httpapi.Server, *clock.FakeClock, *store.Store) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_590_000_000)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "http.db"), clk, store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.EnsureOwner(ctx, "test-owner", "Test Owner"); err != nil {
		t.Fatalf("owner: %v", err)
	}
	auth := httpapi.DevTokenAuthenticator{
		Owner:  "test-owner",
		Device: "test-dev",
		Token:  "test-bearer-secret",
	}
	return httpapi.NewServer(st, auth, nil), clk, st
}

func authedReq(method, url string, body []byte) *http.Request {
	req := httptest.NewRequest(method, url, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-bearer-secret")
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestHTTPFailClosedAndLoopbackValidation(t *testing.T) {
	if err := httpapi.ValidateListenAddress("0.0.0.0:8080", false, "", ""); err == nil {
		t.Fatal("expected non-loopback address without TLS to be rejected")
	}
	if err := httpapi.ValidateListenAddress("127.0.0.1:8080", false, "", ""); err != nil {
		t.Fatalf("expected loopback address to succeed: %v", err)
	}

	ctx := context.Background()
	clk := clock.NewFakeClock(100)
	st, _ := store.Open(ctx, filepath.Join(t.TempDir(), "fail.db"), clk, store.DefaultBudgetPolicy())
	defer func() { _ = st.Close() }()
	_ = st.Migrate(ctx)

	failSrv := httpapi.NewServer(st, nil, nil)
	rec := httptest.NewRecorder()
	failSrv.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/diagnostics", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 fail-closed without auth, got %d", rec.Code)
	}

	// Query-string tokens must also be rejected per reference/api.md.
	srv, _, _ := setupHTTPTest(t)
	qRec := httptest.NewRecorder()
	srv.ServeHTTP(qRec, httptest.NewRequest("GET", "/v1/diagnostics?token=test-bearer-secret", nil))
	if qRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected query token to be rejected with 401, got %d", qRec.Code)
	}
}

func TestHTTPEndToEndTaskLifecycleAndBounds(t *testing.T) {
	srv, clk, _ := setupHTTPTest(t)

	// Health & readiness probes succeed without auth.
	for _, path := range []string{"/healthz", "/readyz"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on %s, got %d", path, rec.Code)
		}
	}

	// Oversized request (>64 KiB) returns 413 Payload Too Large.
	bigBody := []byte(`{"operation":"fixture.echo","target":"cloud-worker","revision":"r1","payload":{"data":"` + strings.Repeat("a", 70*1024) + `"}}`)
	bigReq := authedReq("POST", "/v1/tasks", bigBody)
	bigReq.Header.Set("Idempotency-Key", "big-1")
	bigRec := httptest.NewRecorder()
	srv.ServeHTTP(bigRec, bigReq)
	if bigRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized body, got %d", bigRec.Code)
	}

	// Valid task creation returns 202 and durable initial event.
	validBody := []byte(`{"operation":"project.preview","target":"cloud-worker","project":"beunwrapd-fixture","revision":"demo-r1"}`)
	createReq := authedReq("POST", "/v1/tasks", validBody)
	createReq.Header.Set("Idempotency-Key", "http-task-1")
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 on create, got %d (%s)", createRec.Code, createRec.Body.String())
	}
	var created tasks.CreateTaskResult
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)

	// Claim step.
	claimRec := httptest.NewRecorder()
	srv.ServeHTTP(claimRec, authedReq("POST", "/v1/steps/claim", []byte(`{"worker":"w-http"}`)))
	if claimRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on claim, got %d", claimRec.Code)
	}
	var claimed tasks.ClaimedStep
	_ = json.Unmarshal(claimRec.Body.Bytes(), &claimed)

	// Expire lease and reclaim generation 2.
	clk.AdvanceMS(61_000)
	claim2Rec := httptest.NewRecorder()
	srv.ServeHTTP(claim2Rec, authedReq("POST", "/v1/steps/claim", []byte(`{"worker":"w-http-2"}`)))
	if claim2Rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on gen2 claim, got %d", claim2Rec.Code)
	}

	// Stale generation 1 receipt returns 409 Conflict.
	staleBody, _ := json.Marshal(map[string]any{
		"worker":        "w-http",
		"generation":    claimed.Generation,
		"operation_key": claimed.OperationKey,
		"result":        "verified",
		"receipt":       "stale",
	})
	staleRec := httptest.NewRecorder()
	srv.ServeHTTP(staleRec, authedReq("POST", "/v1/steps/"+created.TaskID+"/"+claimed.Step+"/receipt", staleBody))
	if staleRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for stale generation receipt, got %d (%s)", staleRec.Code, staleRec.Body.String())
	}

	// Shutdown readiness check flips to 503.
	srv.BeginShutdown()
	readyRec := httptest.NewRecorder()
	srv.ServeHTTP(readyRec, httptest.NewRequest("GET", "/readyz", nil))
	if readyRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 after BeginShutdown, got %d", readyRec.Code)
	}
}
