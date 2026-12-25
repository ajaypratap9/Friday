package httpapi_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ajay/friday/internal/auth"
	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/httpapi"
	"github.com/ajay/friday/internal/models"
	"github.com/ajay/friday/internal/policy"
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
	authSvc := auth.NewService(st)
	ownerPub, _, _ := ed25519.GenerateKey(rand.Reader)
	ownerPEM, _ := auth.EncodeEd25519PublicKeyPEM(ownerPub)
	if _, err := authSvc.BootstrapOwner(ctx, "test-owner", "Test Owner", "pk-http", ownerPEM, "passkey_ed25519"); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	authenticator := auth.DeviceSessionAuthenticator{
		Service: authSvc,
		DevFallback: httpapi.DevTokenAuthenticator{
			Owner:  "test-owner",
			Device: "test-dev",
			Token:  "test-bearer-secret",
		},
	}
	return httpapi.NewServer(st, authenticator, nil), clk, st
}

func authedReq(method, url string, body []byte) *http.Request {
	return authedWithToken(method, url, body, "test-bearer-secret")
}

func authedWithToken(method, url string, body []byte, token string) *http.Request {
	req := httptest.NewRequest(method, url, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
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

	for _, path := range []string{"/healthz", "/readyz"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on %s, got %d", path, rec.Code)
		}
	}

	bigBody := []byte(`{"operation":"fixture.echo","target":"cloud-worker","revision":"r1","payload":{"data":"` + strings.Repeat("a", 70*1024) + `"}}`)
	bigReq := authedReq("POST", "/v1/tasks", bigBody)
	bigReq.Header.Set("Idempotency-Key", "big-1")
	bigRec := httptest.NewRecorder()
	srv.ServeHTTP(bigRec, bigReq)
	if bigRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized body, got %d", bigRec.Code)
	}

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

	claimRec := httptest.NewRecorder()
	srv.ServeHTTP(claimRec, authedReq("POST", "/v1/steps/claim", []byte(`{"worker":"w-http"}`)))
	if claimRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on claim, got %d", claimRec.Code)
	}
	var claimed tasks.ClaimedStep
	_ = json.Unmarshal(claimRec.Body.Bytes(), &claimed)

	clk.AdvanceMS(61_000)
	claim2Rec := httptest.NewRecorder()
	srv.ServeHTTP(claim2Rec, authedReq("POST", "/v1/steps/claim", []byte(`{"worker":"w-http-2"}`)))
	if claim2Rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on gen2 claim, got %d", claim2Rec.Code)
	}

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

	srv.BeginShutdown()
	readyRec := httptest.NewRecorder()
	srv.ServeHTTP(readyRec, httptest.NewRequest("GET", "/readyz", nil))
	if readyRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 after BeginShutdown, got %d", readyRec.Code)
	}
}

func TestHTTPPhase3PairingPresenceAndRevocation(t *testing.T) {
	srv, clk, _ := setupHTTPTest(t)

	// 1. Trusted owner issues QR pairing challenge.
	pairRec := httptest.NewRecorder()
	srv.ServeHTTP(pairRec, authedReq("POST", "/v1/pairings", []byte(`{"device_name":"Ajay Laptop"}`)))
	if pairRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on pairing create, got %d (%s)", pairRec.Code, pairRec.Body.String())
	}
	var chal auth.PairingChallenge
	_ = json.Unmarshal(pairRec.Body.Bytes(), &chal)

	// 2. New device claims pairing with Ed25519 signature.
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	pubPEM, _ := auth.EncodeEd25519PublicKeyPEM(pub)
	sig := base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte(chal.PairingID+"|"+chal.Challenge+"|Ajay Laptop")))
	claimBody, _ := json.Marshal(map[string]any{
		"challenge":           chal.Challenge,
		"device_name":         "Ajay Laptop",
		"platform":            "linux",
		"public_key_pem":      pubPEM,
		"challenge_signature": sig,
		"requested_mode":      "wake_only",
	})
	claimRec := httptest.NewRecorder()
	srv.ServeHTTP(claimRec, authedWithToken("POST", "/v1/pairings/"+chal.PairingID+"/claim", claimBody, ""))
	if claimRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on claim, got %d (%s)", claimRec.Code, claimRec.Body.String())
	}

	// 3. Trusted owner approves pairing; second approve on same QR fails 409.
	appBody, _ := json.Marshal(map[string]any{"short_code": chal.ShortCode, "device_id": "laptop-http", "approved_mode": "wake_only"})
	appRec := httptest.NewRecorder()
	srv.ServeHTTP(appRec, authedReq("POST", "/v1/pairings/"+chal.PairingID+"/approve", appBody))
	if appRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on approve, got %d (%s)", appRec.Code, appRec.Body.String())
	}
	var sess auth.ApprovedSession
	_ = json.Unmarshal(appRec.Body.Bytes(), &sess)

	dupAppRec := httptest.NewRecorder()
	srv.ServeHTTP(dupAppRec, authedReq("POST", "/v1/pairings/"+chal.PairingID+"/approve", appBody))
	if dupAppRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate approve, got %d", dupAppRec.Code)
	}

	// 4. Targeting wake_only device creates task in waiting_device state with reason DEVICE_WAKE_ONLY.
	taskReq := authedWithToken("POST", "/v1/tasks", []byte(`{"operation":"workspace.open_sample","target":"laptop-http","revision":"r1"}`), sess.AccessToken)
	taskReq.Header.Set("Idempotency-Key", "wake-only-task-1")
	taskRec := httptest.NewRecorder()
	srv.ServeHTTP(taskRec, taskReq)
	if taskRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 on wake_only task, got %d (%s)", taskRec.Code, taskRec.Body.String())
	}
	var tr tasks.CreateTaskResult
	_ = json.Unmarshal(taskRec.Body.Bytes(), &tr)
	if tr.State != "waiting_device" || tr.Reason != "DEVICE_WAKE_ONLY" {
		t.Fatalf("expected waiting_device + DEVICE_WAKE_ONLY, got %+v", tr)
	}

	// 5. Device upgrades capabilities to remote_ready (rev=2), heartbeat expires past 90s -> last_seen.
	capRec := httptest.NewRecorder()
	srv.ServeHTTP(capRec, authedWithToken("PUT", "/v1/devices/self/capabilities", []byte(`{"revision":2,"mode":"remote_ready","capabilities":["open_sample"]}`), sess.AccessToken))
	if capRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on capability update, got %d (%s)", capRec.Code, capRec.Body.String())
	}
	clk.AdvanceMS(95_000)
	listRec := httptest.NewRecorder()
	srv.ServeHTTP(listRec, authedWithToken("GET", "/v1/devices", nil, sess.AccessToken))
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), `"presence_status":"last_seen"`) {
		t.Fatalf("expected last_seen status past 90s, got %d %s", listRec.Code, listRec.Body.String())
	}

	// 6. Owner revokes laptop-http -> cached bearer token immediately fails with 401.
	revRec := httptest.NewRecorder()
	srv.ServeHTTP(revRec, authedReq("DELETE", "/v1/devices/laptop-http", []byte(`{"confirm":true,"reason":"test-revoke"}`)))
	if revRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on revoke, got %d (%s)", revRec.Code, revRec.Body.String())
	}
	afterRevRec := httptest.NewRecorder()
	srv.ServeHTTP(afterRevRec, authedWithToken("GET", "/v1/devices", nil, sess.AccessToken))
	if afterRevRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after revocation, got %d", afterRevRec.Code)
	}
}

func TestHTTPPhase4ModelRoutingAndPrivacy(t *testing.T) {
	srv, clk, _ := setupHTTPTest(t)
	cfg, err := policy.LoadAndValidateConfig([]byte(`{
		"mode":"mock",
		"allow_paid":false,
		"roles":{
			"chat":{"provider":"gemini","account":"google-A","project":"friday-chat-A","credential":"GEMINI_CHAT_KEY","model":"gemini-3.5-flash-lite"},
			"plan":{"provider":"gemini","account":"google-B","project":"friday-plan-B","credential":"GEMINI_PLAN_KEY","model":"gemini-helium"},
			"live":{"provider":"gemini","account":"google-C","project":"friday-live-C","credential":"GEMINI_LIVE_KEY","model":"gemini-live-duplex-1"},
			"fallback":{"provider":"groq","account":"groq-D","project":"friday-rescue","credential":"GROQ_FALLBACK_KEY","model":"openai/gpt-oss-20b"}
		},
		"fallback_on":["timeout_before_output","429","502","503","504"],
		"fallback_from":["chat","plan"],
		"fallback_modalities":["text"],
		"max_fallbacks":1,
		"allow_cross_account_rotation":false,
		"allow_unattended_media":false
	}`))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	router, err := models.NewMockRouter(cfg, clk)
	if err != nil {
		t.Fatalf("mock router: %v", err)
	}
	srv.SetModelRouter(router)

	statusRec := httptest.NewRecorder()
	srv.ServeHTTP(statusRec, authedReq("GET", "/v1/models/status", nil))
	if statusRec.Code != http.StatusOK || !strings.Contains(statusRec.Body.String(), `"google-A"`) {
		t.Fatalf("expected 200 model status, got %d %s", statusRec.Code, statusRec.Body.String())
	}

	routeRec := httptest.NewRecorder()
	srv.ServeHTTP(routeRec, authedReq("POST", "/v1/models/route", []byte(`{"request_id":"http-m1","purpose":"simple_qa","modality":"text","sensitivity":"PUBLIC_TEST","provider_grant":true,"prompt":"Hello Friday"}`)))
	if routeRec.Code != http.StatusOK || !strings.Contains(routeRec.Body.String(), `"simulated":true`) {
		t.Fatalf("expected simulated mock route response, got %d %s", routeRec.Code, routeRec.Body.String())
	}

	privRec := httptest.NewRecorder()
	srv.ServeHTTP(privRec, authedReq("POST", "/v1/models/route", []byte(`{"request_id":"http-m2","purpose":"simple_qa","modality":"text","sensitivity":"LOCAL_ONLY","provider_grant":true,"prompt":"Private screen"}`)))
	if privRec.Code != http.StatusOK || !strings.Contains(privRec.Body.String(), `"local_only_held":true`) {
		t.Fatalf("expected local_only_held=true, got %d %s", privRec.Code, privRec.Body.String())
	}
}

func TestHTTPAdminLoginPreProvisionedOnly(t *testing.T) {
	srv, _, _ := setupHTTPTest(t)
	srv.SetAdminLoginConfig(httpapi.AdminLoginConfig{
		Owner:       "ajay",
		DisplayName: "Ajay Pratap Singh",
		Username:    "ajay",
		Password:    "test-pass-synthetic",
		AccessToken: "test-token",
	})

	badRec := httptest.NewRecorder()
	badReq := httptest.NewRequest("POST", "/v1/auth/login", bytes.NewReader([]byte(`{"username":"ajay","password":"wrong"}`)))
	srv.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong password, got %d", badRec.Code)
	}

	okRec := httptest.NewRecorder()
	okReq := httptest.NewRequest("POST", "/v1/auth/login", bytes.NewReader([]byte(`{"username":"ajay","password":"test-pass-synthetic"}`)))
	srv.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK || !strings.Contains(okRec.Body.String(), `"access_token":"test-token"`) || !strings.Contains(okRec.Body.String(), `"role":"admin"`) {
		t.Fatalf("expected 200 admin login with bearer token, got %d %s", okRec.Code, okRec.Body.String())
	}

	signupRec := httptest.NewRecorder()
	signupReq := httptest.NewRequest("POST", "/v1/auth/signup", bytes.NewReader([]byte(`{"username":"new"}`)))
	srv.ServeHTTP(signupRec, signupReq)
	if signupRec.Code != http.StatusNotFound && signupRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected signup route absent, got %d", signupRec.Code)
	}
}

func TestHTTPTeammateRoleRestrictedToReadOnlyChat(t *testing.T) {
	srv, clk, _ := setupHTTPTest(t)
	cfg, err := policy.LoadAndValidateConfig([]byte(`{
		"mode":"mock",
		"allow_paid":false,
		"roles":{
			"chat":{"provider":"gemini","account":"google-A","project":"friday-chat-A","credential":"GEMINI_CHAT_KEY","model":"gemini-3.5-flash-lite"},
			"plan":{"provider":"gemini","account":"google-B","project":"friday-plan-B","credential":"GEMINI_PLAN_KEY","model":"gemini-helium"},
			"live":{"provider":"gemini","account":"google-C","project":"friday-live-C","credential":"GEMINI_LIVE_KEY","model":"gemini-live-duplex-1"},
			"fallback":{"provider":"groq","account":"groq-D","project":"friday-rescue","credential":"GROQ_FALLBACK_KEY","model":"openai/gpt-oss-20b"}
		},
		"fallback_on":["timeout_before_output","429","502","503","504"],
		"fallback_from":["chat","plan"],
		"fallback_modalities":["text"],
		"max_fallbacks":1,
		"allow_cross_account_rotation":false,
		"allow_unattended_media":false
	}`))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	router, err := models.NewMockRouter(cfg, clk)
	if err != nil {
		t.Fatalf("router: %v", err)
	}
	srv.SetModelRouter(router)
	srv.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
		Owner:       "team:rahul",
		DisplayName: "Rahul Team",
		Username:    "rahul",
		Password:    "team-pass-synthetic",
		Role:        "teammate",
		AccessToken: "team-bearer-tok",
	})

	loginRec := httptest.NewRecorder()
	srv.ServeHTTP(loginRec, httptest.NewRequest("POST", "/v1/auth/login", bytes.NewReader([]byte(`{"username":"rahul","password":"team-pass-synthetic"}`))))
	if loginRec.Code != http.StatusOK || !strings.Contains(loginRec.Body.String(), `"role":"teammate"`) {
		t.Fatalf("expected teammate login 200, got %d %s", loginRec.Code, loginRec.Body.String())
	}

	// Admin endpoints must fail closed with 403 for teammate token.
	for _, tc := range []struct {
		method string
		path   string
		body   []byte
	}{
		{"GET", "/v1/devices", nil},
		{"GET", "/v1/models/status", nil},
		{"GET", "/v1/diagnostics", nil},
		{"POST", "/v1/tasks", []byte(`{"operation":"workspace.open_sample"}`)},
		{"POST", "/v1/pairings", []byte(`{}`)},
	} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, authedWithToken(tc.method, tc.path, tc.body, "team-bearer-tok"))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for teammate %s %s, got %d %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Model route forces role=chat even if teammate attempts complex_plan.
	routeRec := httptest.NewRecorder()
	srv.ServeHTTP(routeRec, authedWithToken("POST", "/v1/models/route", []byte(`{"request_id":"tm-1","purpose":"complex_plan","modality":"text","sensitivity":"SHARED","provider_grant":true,"prompt":"Hi Friday"}`), "team-bearer-tok"))
	if routeRec.Code != http.StatusOK || !strings.Contains(routeRec.Body.String(), `"role":"chat"`) {
		t.Fatalf("expected forced chat role for teammate, got %d %s", routeRec.Code, routeRec.Body.String())
	}

	// Admin and teammate chat snapshots remain strictly isolated.
	srv.ServeHTTP(httptest.NewRecorder(), authedReq("POST", "/v1/messages", []byte(`{"thread_id":"admin-t","client_id":"a1","body":"Admin private message"}`)))
	tmSnap := httptest.NewRecorder()
	srv.ServeHTTP(tmSnap, authedWithToken("GET", "/v1/snapshot", nil, "team-bearer-tok"))
	if tmSnap.Code != http.StatusOK || strings.Contains(tmSnap.Body.String(), "Admin private message") {
		t.Fatalf("teammate snapshot must not leak admin messages: %d %s", tmSnap.Code, tmSnap.Body.String())
	}
}

func TestHTTPPhase8MemoryAndRemindersEndpoints(t *testing.T) {
	srv, clk, _ := setupHTTPTest(t)
	srv.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
		Owner:       "team:ravi",
		Username:    "ravi",
		Role:        "teammate",
		AccessToken: "ravi-tok",
	})

	// Teammate is strictly forbidden on /v1/memory and /v1/reminders.
	for _, tc := range []struct {
		method, path string
	}{
		{"GET", "/v1/memory"},
		{"GET", "/v1/reminders"},
	} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, authedWithToken(tc.method, tc.path, nil, "ravi-tok"))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for teammate %s %s, got %d", tc.method, tc.path, rec.Code)
		}
	}

	// Write a fact, pin it, search via alias, then forget it.
	wRec := httptest.NewRecorder()
	srv.ServeHTTP(wRec, authedReq("POST", "/v1/memory", []byte(`{"record_type":"episode","project":"BeUnwrapd","sensitivity":"SHARED","content_text":"BeUnwrapd presentation moved to 14:00 IST","source_ref":"chat:phone","aliases":["Unfoldd"]}`)))
	if wRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 memory write, got %d %s", wRec.Code, wRec.Body.String())
	}
	var wOut struct {
		Record struct {
			MemoryID string `json:"memory_id"`
			Version  int64  `json:"version"`
		} `json:"record"`
	}
	_ = json.Unmarshal(wRec.Body.Bytes(), &wOut)

	sRec := httptest.NewRecorder()
	srv.ServeHTTP(sRec, authedReq("GET", "/v1/memory?query=Unfoldd", nil))
	if sRec.Code != http.StatusOK || !strings.Contains(sRec.Body.String(), "BeUnwrapd") {
		t.Fatalf("expected alias search hit for Unfoldd, got %d %s", sRec.Code, sRec.Body.String())
	}

	pRec := httptest.NewRecorder()
	srv.ServeHTTP(pRec, authedReq("PATCH", "/v1/memory/"+wOut.Record.MemoryID, []byte(`{"pinned":true}`)))
	if pRec.Code != http.StatusOK || !strings.Contains(pRec.Body.String(), `"pinned":true`) {
		t.Fatalf("expected pin success, got %d %s", pRec.Code, pRec.Body.String())
	}

	dRec := httptest.NewRecorder()
	srv.ServeHTTP(dRec, authedReq("DELETE", "/v1/memory/"+wOut.Record.MemoryID+"?expected_version=2", nil))
	if dRec.Code != http.StatusOK || !strings.Contains(dRec.Body.String(), `"forgotten":true`) {
		t.Fatalf("expected delete/forget success, got %d %s", dRec.Code, dRec.Body.String())
	}

	// Reminders create & shift flow
	cRem := httptest.NewRecorder()
	srv.ServeHTTP(cRem, authedReq("POST", "/v1/reminders", []byte(`{"title":"Project Exam","local_time":"2026-12-25 13:00","iana_zone":"Asia/Kolkata","lead_minutes":30}`)))
	if cRem.Code != http.StatusCreated {
		t.Fatalf("expected 201 create reminder, got %d %s", cRem.Code, cRem.Body.String())
	}
	clk.AdvanceMS(1000)
	shRec := httptest.NewRecorder()
	srv.ServeHTTP(shRec, authedReq("POST", "/v1/reminders/shift", []byte(`{"target_hint":"Exam","new_local_time":"14:00"}`)))
	if shRec.Code != http.StatusOK || !strings.Contains(shRec.Body.String(), `"updated":true`) || !strings.Contains(shRec.Body.String(), "13:30") {
		t.Fatalf("expected shifted 13:30 reminder confirmation, got %d %s", shRec.Code, shRec.Body.String())
	}
}

func TestHTTPPhase9ArtifactsAndBrowserTakeover(t *testing.T) {
	srv, _, _ := setupHTTPTest(t)

	// Without an online cloud-worker, browser.layout_check cleanly enters waiting_device (NO_WORKER).
	layoutReq := authedReq("POST", "/v1/tasks", []byte(`{"operation":"browser.layout_check","target":"cloud-worker","project":"checkout-preview","revision":"rev-9","payload":{"widths_px":[360,390,1440],"publish":false}}`))
	layoutReq.Header.Set("Idempotency-Key", "p09-http-layout-1")
	layoutRec := httptest.NewRecorder()
	srv.ServeHTTP(layoutRec, layoutReq)
	if layoutRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 accepted, got %d (%s)", layoutRec.Code, layoutRec.Body.String())
	}
	var created tasks.CreateTaskResult
	_ = json.Unmarshal(layoutRec.Body.Bytes(), &created)
	if created.State != "waiting_device" || created.Reason != "NO_WORKER" {
		t.Fatalf("expected waiting_device/NO_WORKER, got %+v", created)
	}

	// List tasks should include created browser task.
	listRec := httptest.NewRecorder()
	srv.ServeHTTP(listRec, authedReq("GET", "/v1/tasks?limit=10", nil))
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), created.TaskID) {
		t.Fatalf("expected task %s in GET /v1/tasks, got %d (%s)", created.TaskID, listRec.Code, listRec.Body.String())
	}

	// When a cloud-worker connects and claims, waiting_device transitions cleanly to running.
	claimRec := httptest.NewRecorder()
	srv.ServeHTTP(claimRec, authedReq("POST", "/v1/steps/claim", []byte(`{"worker":"cloud-worker-1"}`)))
	if claimRec.Code != http.StatusOK || !strings.Contains(claimRec.Body.String(), created.TaskID) {
		t.Fatalf("expected cloud-worker-1 to claim waiting task, got %d (%s)", claimRec.Code, claimRec.Body.String())
	}

	// Artifact create + SHA-256 verification + complete + content download.
	artCreate := httptest.NewRecorder()
	srv.ServeHTTP(artCreate, authedReq("POST", "/v1/artifacts", []byte(`{"task_id":"`+created.TaskID+`","media_class":"SHARED","mime_type":"text/plain","size_bytes":11,"audience":"owner","revision":"rev-9","summary_json":"{\"overflow_px\":0}"}`)))
	if artCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201 on create artifact, got %d (%s)", artCreate.Code, artCreate.Body.String())
	}
	var artRec struct {
		ArtifactID string `json:"artifact_id"`
	}
	_ = json.Unmarshal(artCreate.Body.Bytes(), &artRec)

	// sha256("hello world") = b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9
	completeRec := httptest.NewRecorder()
	srv.ServeHTTP(completeRec, authedReq("POST", "/v1/artifacts/"+artRec.ArtifactID+"/complete", []byte(`{"sha256":"b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9","content_text":"hello world"}`)))
	if completeRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on complete artifact, got %d (%s)", completeRec.Code, completeRec.Body.String())
	}

	contentRec := httptest.NewRecorder()
	srv.ServeHTTP(contentRec, authedReq("GET", "/v1/artifacts/"+artRec.ArtifactID+"/content", nil))
	if contentRec.Code != http.StatusOK || contentRec.Body.String() != "hello world" {
		t.Fatalf("expected downloaded artifact content, got %d (%q)", contentRec.Code, contentRec.Body.String())
	}

	// Browser takeover pause -> resume -> stop lifecycle.
	pauseRec := httptest.NewRecorder()
	srv.ServeHTTP(pauseRec, authedReq("POST", "/v1/tasks/"+created.TaskID+"/takeover/pause", []byte(`{"origin_url":"http://127.0.0.1:4173/login"}`)))
	if pauseRec.Code != http.StatusOK || !strings.Contains(pauseRec.Body.String(), `"snapshot_suspended":true`) {
		t.Fatalf("expected paused takeover, got %d (%s)", pauseRec.Code, pauseRec.Body.String())
	}
	resumeRec := httptest.NewRecorder()
	srv.ServeHTTP(resumeRec, authedReq("POST", "/v1/tasks/"+created.TaskID+"/takeover/resume", nil))
	if resumeRec.Code != http.StatusOK || !strings.Contains(resumeRec.Body.String(), `"generation":2`) {
		t.Fatalf("expected resumed takeover gen 2, got %d (%s)", resumeRec.Code, resumeRec.Body.String())
	}
	stopRec := httptest.NewRecorder()
	srv.ServeHTTP(stopRec, authedReq("POST", "/v1/tasks/"+created.TaskID+"/takeover/stop", nil))
	if stopRec.Code != http.StatusOK || !strings.Contains(stopRec.Body.String(), `"state":"stopped"`) {
		t.Fatalf("expected stopped takeover, got %d %s", stopRec.Code, stopRec.Body.String())
	}
}

func TestHTTPPhase10LiveAudioVideoAndInterruption(t *testing.T) {
	srv, _, _ := setupHTTPTest(t)

	// Start consented live call with denied camera -> audio active, camera off, store_disabled=true (P10-02).
	startRec := httptest.NewRecorder()
	srv.ServeHTTP(startRec, authedReq("POST", "/v1/live/sessions", []byte(`{"user_initiated":true,"sensitivity":"PUBLIC_TEST","provider_grant":true,"mic_permitted":true,"camera_requested":true,"requested_camera_mode":"dual","camera_permitted":false}`)))
	if startRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on start live session, got %d (%s)", startRec.Code, startRec.Body.String())
	}
	var sess struct {
		SessionID          string `json:"session_id"`
		StoreDisabled      bool   `json:"store_disabled"`
		MicActive          bool   `json:"mic_active"`
		CameraActive       bool   `json:"camera_active"`
		TurnGeneration     int64  `json:"turn_generation"`
		CameraDeniedNotice string `json:"camera_denied_notice"`
	}
	_ = json.Unmarshal(startRec.Body.Bytes(), &sess)
	if !sess.StoreDisabled || !sess.MicActive || sess.CameraActive || sess.CameraDeniedNotice == "" {
		t.Fatalf("unexpected live start state: %+v", sess)
	}

	// Turn 1 against Presentation.
	t1Rec := httptest.NewRecorder()
	srv.ServeHTTP(t1Rec, authedReq("POST", "/v1/live/sessions/"+sess.SessionID+"/turn", []byte(`{"turn_generation":1,"transcript":"Ajay check Presentation status"}`)))
	if t1Rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on live turn 1, got %d (%s)", t1Rec.Code, t1Rec.Body.String())
	}

	// P10-01 Interrupt and pivot to BeUnwrapd -> stale generation 1 returns 409 Conflict.
	intRec := httptest.NewRecorder()
	srv.ServeHTTP(intRec, authedReq("POST", "/v1/live/sessions/"+sess.SessionID+"/interrupt", []byte(`{"reason":"barge_in","target":"BeUnwrapd"}`)))
	if intRec.Code != http.StatusOK || !strings.Contains(intRec.Body.String(), `"turn_generation":2`) {
		t.Fatalf("expected interrupt pivot gen 2, got %d (%s)", intRec.Code, intRec.Body.String())
	}
	staleTurn := httptest.NewRecorder()
	srv.ServeHTTP(staleTurn, authedReq("POST", "/v1/live/sessions/"+sess.SessionID+"/turn", []byte(`{"turn_generation":1,"transcript":"stale chunk"}`)))
	if staleTurn.Code != http.StatusConflict {
		t.Fatalf("expected 409 STALE_TURN_GENERATION for gen 1, got %d (%s)", staleTurn.Code, staleTurn.Body.String())
	}

	// P10-04 Drop -> End -> Late Reconnect refuses restart (409).
	dropRec := httptest.NewRecorder()
	srv.ServeHTTP(dropRec, authedReq("POST", "/v1/live/sessions/"+sess.SessionID+"/drop", nil))
	if dropRec.Code != http.StatusOK || !strings.Contains(dropRec.Body.String(), `"state":"reconnecting"`) {
		t.Fatalf("expected reconnecting state, got %d (%s)", dropRec.Code, dropRec.Body.String())
	}
	endRec := httptest.NewRecorder()
	srv.ServeHTTP(endRec, authedReq("POST", "/v1/live/sessions/"+sess.SessionID+"/end", nil))
	if endRec.Code != http.StatusOK || !strings.Contains(endRec.Body.String(), `"mic_active":false`) {
		t.Fatalf("expected closed call with mic_active=false, got %d (%s)", endRec.Code, endRec.Body.String())
	}
	reconnRec := httptest.NewRecorder()
	srv.ServeHTTP(reconnRec, authedReq("POST", "/v1/live/sessions/"+sess.SessionID+"/reconnect", []byte(`{"mic_permitted":true}`)))
	if reconnRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on reconnect after hangup, got %d (%s)", reconnRec.Code, reconnRec.Body.String())
	}
}

func TestHTTPPhase11AlertsAndAtomicCallClaim(t *testing.T) {
	srv, clk, _ := setupHTTPTest(t)

	// Opt in to incident call invitations (outside quiet hours).
	prefRec := httptest.NewRecorder()
	srv.ServeHTTP(prefRec, authedReq("PUT", "/v1/alerts/preferences", []byte(`{"call_subscribed":true,"quiet_start_hour":2,"quiet_end_hour":5,"quiet_zone":"Asia/Kolkata"}`)))
	if prefRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on preferences, got %d (%s)", prefRec.Code, prefRec.Body.String())
	}

	// P11-01 Low event: sends 1 chat item, zero call_invite.
	lowRec := httptest.NewRecorder()
	srv.ServeHTTP(lowRec, authedReq("POST", "/v1/alerts/signals", []byte(`{"dedup_key":"ci-build-99","source":"github-ci","severity":"low","summary":"Android release check finished"}`)))
	if lowRec.Code != http.StatusOK || !strings.Contains(lowRec.Body.String(), `"chat_message_sent":true`) || !strings.Contains(lowRec.Body.String(), `"call_invite":null`) {
		t.Fatalf("expected low event chat item with null call_invite, got %d (%s)", lowRec.Code, lowRec.Body.String())
	}

	// P11-02 Two critical health checks -> single call_invite, further signals suppressed by cooldown.
	s1 := httptest.NewRecorder()
	srv.ServeHTTP(s1, authedReq("POST", "/v1/alerts/signals", []byte(`{"dedup_key":"api-503","source":"uptime","severity":"critical","summary":"Prod checkout 503"}`)))
	if s1.Code != http.StatusOK || !strings.Contains(s1.Body.String(), `"call_invite":null`) {
		t.Fatalf("first signal should await second check, got %d (%s)", s1.Code, s1.Body.String())
	}
	clk.AdvanceMS(10_000)
	s2 := httptest.NewRecorder()
	srv.ServeHTTP(s2, authedReq("POST", "/v1/alerts/signals", []byte(`{"dedup_key":"api-503","source":"uptime","severity":"critical","summary":"Prod checkout 503"}`)))
	if s2.Code != http.StatusOK || !strings.Contains(s2.Body.String(), `"should_start_call":true`) {
		t.Fatalf("second critical signal within 2m must trigger single call invite, got %d (%s)", s2.Code, s2.Body.String())
	}
	var sigResp struct {
		CallInvite struct {
			CallID     string `json:"call_id"`
			OpaquePush struct {
				PrivacySafeTitle string `json:"privacy_safe_title"`
			} `json:"opaque_push"`
		} `json:"call_invite"`
	}
	_ = json.Unmarshal(s2.Body.Bytes(), &sigResp)
	if sigResp.CallInvite.CallID == "" || sigResp.CallInvite.OpaquePush.PrivacySafeTitle != "FRIDAY Priority Call" {
		t.Fatalf("missing opaque call invite: %+v", sigResp)
	}

	// P11-03 First accept wins (200), second simultaneous accept fails with 409 CALL_ALREADY_CLAIMED.
	a1 := httptest.NewRecorder()
	srv.ServeHTTP(a1, authedReq("POST", "/v1/calls/"+sigResp.CallInvite.CallID+"/accept", []byte(`{"device_id":"oneplus-phone"}`)))
	if a1.Code != http.StatusOK || !strings.Contains(a1.Body.String(), `"media_ticket":"mtk-`) {
		t.Fatalf("expected 200 winner claim with ticket, got %d (%s)", a1.Code, a1.Body.String())
	}
	a2 := httptest.NewRecorder()
	srv.ServeHTTP(a2, authedReq("POST", "/v1/calls/"+sigResp.CallInvite.CallID+"/accept", []byte(`{"device_id":"linux-laptop"}`)))
	if a2.Code != http.StatusConflict {
		t.Fatalf("expected 409 on second device accept, got %d (%s)", a2.Code, a2.Body.String())
	}

	// P11-04 Delayed push accept past 35s returns 410 INVITE_EXPIRED.
	lateInvRec := httptest.NewRecorder()
	srv.ServeHTTP(lateInvRec, authedReq("POST", "/v1/calls", []byte(`{"reason":"Slow push test","ttl_seconds":35}`)))
	if lateInvRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 create call invite, got %d", lateInvRec.Code)
	}
	var lateInv struct {
		CallID string `json:"call_id"`
	}
	_ = json.Unmarshal(lateInvRec.Body.Bytes(), &lateInv)
	clk.AdvanceMS(40_000)
	lateAcc := httptest.NewRecorder()
	srv.ServeHTTP(lateAcc, authedReq("POST", "/v1/calls/"+lateInv.CallID+"/accept", []byte(`{"device_id":"oneplus-phone"}`)))
	if lateAcc.Code != http.StatusGone {
		t.Fatalf("expected 410 INVITE_EXPIRED, got %d (%s)", lateAcc.Code, lateAcc.Body.String())
	}
}

func TestHTTPPhase12UtilityCapabilitySyncAndStaleRevision(t *testing.T) {
	srv, _, st := setupHTTPTest(t)
	ctx := context.Background()

	// Seed paired device and test monotonic coarse capability manifest updates (R03, R14).
	if _, err := st.Writer().ExecContext(
		ctx,
		`INSERT INTO devices(owner, device, epoch, mode, display_name, platform, last_seen_utc)
		 VALUES ('test-owner', 'test-dev', 1, 'remote_ready', 'OnePlus CPH2613', 'android', 1766590000000)`,
	); err != nil {
		t.Fatalf("seed device: %v", err)
	}
	if _, err := st.Writer().ExecContext(
		ctx,
		`INSERT INTO device_keys(owner, device, key_id, public_key_pem, capability_revision, capabilities_json, last_seen_utc)
		 VALUES ('test-owner', 'test-dev', 'k1', 'pub', 1, '["mic:granted"]', 1766590000000)`,
	); err != nil {
		t.Fatalf("seed device_key: %v", err)
	}

	// Rev 2 updates coarse capability flags cleanly.
	r2 := httptest.NewRecorder()
	srv.ServeHTTP(r2, authedReq("PUT", "/v1/devices/self/capabilities", []byte(`{"revision":2,"mode":"remote_ready","capabilities":["mic:granted","contacts:picker_only","hotspot:local_only"]}`)))
	if r2.Code != http.StatusOK || !strings.Contains(r2.Body.String(), `"access_revision":2`) {
		t.Fatalf("expected 200 on rev 2 capabilities sync, got %d (%s)", r2.Code, r2.Body.String())
	}

	// Rev 3 records local mic revocation cleanly on coordinator.
	r3 := httptest.NewRecorder()
	srv.ServeHTTP(r3, authedReq("PUT", "/v1/devices/self/capabilities", []byte(`{"revision":3,"mode":"remote_ready","capabilities":["mic:revoked","contacts:picker_only","hotspot:local_only"]}`)))
	if r3.Code != http.StatusOK || !strings.Contains(r3.Body.String(), `mic:revoked`) {
		t.Fatalf("expected 200 on rev 3 revocation sync, got %d (%s)", r3.Code, r3.Body.String())
	}

	// Replaying stale rev 2 fails with 409 STALE_REVISION.
	stale := httptest.NewRecorder()
	srv.ServeHTTP(stale, authedReq("PUT", "/v1/devices/self/capabilities", []byte(`{"revision":2,"mode":"remote_ready","capabilities":["mic:granted"]}`)))
	if stale.Code != http.StatusConflict {
		t.Fatalf("expected 409 STALE_REVISION, got %d (%s)", stale.Code, stale.Body.String())
	}
}

func TestHTTPPhase13ReviewedToolsAndTeammateForbidden(t *testing.T) {
	srv, _, st := setupHTTPTest(t)
	if err := st.EnsureOwner(context.Background(), "team:alice", "Alice Team"); err != nil {
		t.Fatalf("ensure teammate owner: %v", err)
	}
	srv.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
		Owner:       "team:alice",
		Username:    "alice",
		DisplayName: "Alice Team",
		Role:        "teammate",
		AccessToken: "team-alice-tok",
	})

	// Teammate is strictly blocked (403) from tool registry routes.
	teamList := httptest.NewRecorder()
	srv.ServeHTTP(teamList, authedWithToken("GET", "/v1/tools", nil, "team-alice-tok"))
	if teamList.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for teammate GET /v1/tools, got %d", teamList.Code)
	}

	// Admin proposes a host package after disposable smoke test.
	propBody := []byte(`{
		"tool_id":"TOOL-HTTP-1",
		"name":"libreoffice-calc",
		"version":"24.2.5",
		"publisher":"Document Foundation",
		"license":"MPL-2.0",
		"arch":"x86_64",
		"sha256":"` + strings.Repeat("c", 64) + `",
		"allowed_dirs":["/tmp/friday-jobs"],
		"timeout_ms":15000,
		"verify_cmd":"soffice --version",
		"uninstall_instructions":"apt-get remove -y libreoffice-calc",
		"install_scope":"host",
		"smoke_tested":true,
		"no_host_credentials":true
	}`)
	propRes := httptest.NewRecorder()
	srv.ServeHTTP(propRes, authedReq("POST", "/v1/tools/propose", propBody))
	if propRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 on tool propose, got %d (%s)", propRes.Code, propRes.Body.String())
	}
	var proposed struct {
		ToolID       string `json:"tool_id"`
		ReviewDigest string `json:"review_digest"`
		Status       string `json:"status"`
	}
	if err := json.Unmarshal(propRes.Body.Bytes(), &proposed); err != nil {
		t.Fatalf("decode tool propose: %v", err)
	}
	if proposed.Status != "pending_review" || proposed.ReviewDigest == "" {
		t.Fatalf("unexpected propose state: %+v", proposed)
	}

	// P13-04: Authorizing host execution BEFORE exact owner approval returns 403.
	preAuth := httptest.NewRecorder()
	srv.ServeHTTP(preAuth, authedReq("POST", "/v1/tools/TOOL-HTTP-1/authorize", []byte(`{"target_path":"/tmp/friday-jobs/a.xlsx","host_install":true}`)))
	if preAuth.Code != http.StatusForbidden {
		t.Fatalf("expected 403 before owner approval, got %d (%s)", preAuth.Code, preAuth.Body.String())
	}

	// Exact digest approval enables execution strictly within allowed_dirs.
	appRes := httptest.NewRecorder()
	srv.ServeHTTP(appRes, authedReq("POST", "/v1/tools/TOOL-HTTP-1/approve", []byte(`{"review_digest":"`+proposed.ReviewDigest+`"}`)))
	if appRes.Code != http.StatusOK {
		t.Fatalf("expected 200 on exact approve, got %d (%s)", appRes.Code, appRes.Body.String())
	}

	okAuth := httptest.NewRecorder()
	srv.ServeHTTP(okAuth, authedReq("POST", "/v1/tools/TOOL-HTTP-1/authorize", []byte(`{"target_path":"/tmp/friday-jobs/a.xlsx","host_install":true}`)))
	if okAuth.Code != http.StatusOK {
		t.Fatalf("expected 200 after exact approve, got %d (%s)", okAuth.Code, okAuth.Body.String())
	}

	oobAuth := httptest.NewRecorder()
	srv.ServeHTTP(oobAuth, authedReq("POST", "/v1/tools/TOOL-HTTP-1/authorize", []byte(`{"target_path":"/etc/passwd","host_install":true}`)))
	if oobAuth.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on out-of-bounds target_path, got %d", oobAuth.Code)
	}

	// Uninstall / revoke removes execution rights cleanly.
	delRes := httptest.NewRecorder()
	srv.ServeHTTP(delRes, authedReq("DELETE", "/v1/tools/TOOL-HTTP-1", nil))
	if delRes.Code != http.StatusOK || !strings.Contains(delRes.Body.String(), `"status":"revoked"`) {
		t.Fatalf("expected 200 revoked, got %d (%s)", delRes.Code, delRes.Body.String())
	}
}

func TestHTTPPhase14RecipesDigestsAndTeammateForbidden(t *testing.T) {
	srv, clk, st := setupHTTPTest(t)
	clk.SetUnixMS(1_798_169_400_000) // 09:00 IST (non-quiet)
	if err := st.EnsureOwner(context.Background(), "team:bob", "Bob Team"); err != nil {
		t.Fatalf("ensure teammate: %v", err)
	}
	srv.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
		Owner:       "team:bob",
		Username:    "bob",
		DisplayName: "Bob Team",
		Role:        "teammate",
		AccessToken: "team-bob-tok",
	})

	// Teammate is strictly blocked (403) on recipes and digests.
	if rec := httptest.NewRecorder(); func() int {
		srv.ServeHTTP(rec, authedWithToken("GET", "/v1/recipes", nil, "team-bob-tok"))
		return rec.Code
	}() != http.StatusForbidden {
		t.Fatal("expected 403 for teammate GET /v1/recipes")
	}
	if rec := httptest.NewRecorder(); func() int {
		srv.ServeHTTP(rec, authedWithToken("GET", "/v1/digests", nil, "team-bob-tok"))
		return rec.Code
	}() != http.StatusForbidden {
		t.Fatal("expected 403 for teammate GET /v1/digests")
	}

	// Admin compiles Axe Animation recipe, dry-runs, reviews, schedules, and triggers drift pause (P14-04).
	axeRes := httptest.NewRecorder()
	srv.ServeHTTP(axeRes, authedReq("POST", "/v1/recipes/axe", []byte(`{
		"sample_clip_path":"/tmp/clips/demo.mp4",
		"allowed_output_dir":"/tmp/axe-out",
		"duration_ms":12000,
		"transcript_permitted":true,
		"captions":["Title Card"]
	}`)))
	if axeRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 Axe recipe, got %d (%s)", axeRes.Code, axeRes.Body.String())
	}
	var axe struct {
		RecipeID     string `json:"recipe_id"`
		ReviewDigest string `json:"review_digest"`
		Version      int    `json:"version"`
	}
	_ = json.Unmarshal(axeRes.Body.Bytes(), &axe)

	dryRes := httptest.NewRecorder()
	srv.ServeHTTP(dryRes, authedReq("POST", "/v1/recipes/"+axe.RecipeID+"/dry-run", []byte(`{"sample_inputs_present":true,"output_dir":"/tmp/axe-out","observed_locators":["probe.clip.duration","axe.caption.preview"]}`)))
	if dryRes.Code != http.StatusOK || !strings.Contains(dryRes.Body.String(), `"passed":true`) {
		t.Fatalf("expected passing dry-run, got %d (%s)", dryRes.Code, dryRes.Body.String())
	}

	revRes := httptest.NewRecorder()
	srv.ServeHTTP(revRes, authedReq("POST", "/v1/recipes/"+axe.RecipeID+"/review", []byte(`{"review_digest":"`+axe.ReviewDigest+`"}`)))
	if revRes.Code != http.StatusOK {
		t.Fatalf("expected 200 review, got %d (%s)", revRes.Code, revRes.Body.String())
	}
	var approved struct {
		ApprovedGrantDigest string `json:"approved_grant_digest"`
	}
	_ = json.Unmarshal(revRes.Body.Bytes(), &approved)

	execWrong := httptest.NewRecorder()
	srv.ServeHTTP(execWrong, authedReq("POST", "/v1/recipes/"+axe.RecipeID+"/execute", []byte(`{"grant_digest":"`+approved.ApprovedGrantDigest+`","target_output_dir":"/tmp/wrong-out"}`)))
	if execWrong.Code != http.StatusConflict || !strings.Contains(execWrong.Body.String(), `"paused":true`) {
		t.Fatalf("expected 409 paused on changed output dir, got %d (%s)", execWrong.Code, execWrong.Body.String())
	}

	// Morning digest dedup over HTTP (P14-03).
	dBody := []byte(`{"trigger_key":"http-morning-1","digest_kind":"morning_brief","verified_changes":["Build green"],"source_links":[{"label":"Repo","uri":"https://github.com/ajaypratap9/Friday","kind":"commit"}]}`)
	d1 := httptest.NewRecorder()
	srv.ServeHTTP(d1, authedReq("POST", "/v1/digests/deliver", dBody))
	if d1.Code != http.StatusOK || strings.Contains(d1.Body.String(), `"duplicate_suppressed":true`) {
		t.Fatalf("expected first digest delivered cleanly, got %d (%s)", d1.Code, d1.Body.String())
	}
	d2 := httptest.NewRecorder()
	srv.ServeHTTP(d2, authedReq("POST", "/v1/digests/deliver", dBody))
	if d2.Code != http.StatusOK || !strings.Contains(d2.Body.String(), `"duplicate_suppressed":true`) {
		t.Fatalf("expected duplicate_suppressed=true on duplicate morning trigger, got %d (%s)", d2.Code, d2.Body.String())
	}
}

func TestHTTPPhase15OrchestrationIncidentsHandoffAndTeammateForbidden(t *testing.T) {
	srv, _, st := setupHTTPTest(t)
	if err := st.EnsureOwner(context.Background(), "team:charlie", "Charlie Team"); err != nil {
		t.Fatalf("ensure teammate: %v", err)
	}
	srv.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
		Owner:       "team:charlie",
		Username:    "charlie",
		DisplayName: "Charlie Team",
		Role:        "teammate",
		AccessToken: "team-charlie-tok",
	})

	// Teammate is strictly blocked (403) on specialist orchestration & handoff endpoints.
	for _, route := range []string{"/v1/orchestration/graphs", "/v1/orchestration/handoff", "/v1/incidents/workflow"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, authedWithToken("POST", route, []byte(`{}`), "team-charlie-tok"))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for teammate POST %s, got %d", route, rec.Code)
		}
	}

	// Plan graph -> out-of-grant tool rejected (403, P15-01).
	planRes := httptest.NewRecorder()
	srv.ServeHTTP(planRes, authedReq("POST", "/v1/orchestration/graphs", []byte(`{
		"goal":"Inspect slow checkout",
		"nodes":[{"node_id":"N1","depth":1,"role":"research","allowed_tools":["web.search_cited"],"output_type":"cited_findings"}]
	}`)))
	if planRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 graph plan, got %d (%s)", planRes.Code, planRes.Body.String())
	}
	var planned struct {
		GraphID string `json:"graph_id"`
	}
	_ = json.Unmarshal(planRes.Body.Bytes(), &planned)

	oobDispatch := httptest.NewRecorder()
	srv.ServeHTTP(oobDispatch, authedReq("POST", "/v1/orchestration/graphs/"+planned.GraphID+"/dispatch", []byte(`{
		"node_id":"N1",
		"tool_check":{"requested_tool":"workspace.patch_isolated"},
		"estimated_cost_cents":10
	}`)))
	if oobDispatch.Code != http.StatusForbidden {
		t.Fatalf("expected 403 ROLE_GRANT_DENIED for out-of-grant tool, got %d (%s)", oobDispatch.Code, oobDispatch.Body.String())
	}

	// Phone->laptop handoff detects changed local revision without blind overwrite (409, P15-04).
	hRes := httptest.NewRecorder()
	srv.ServeHTTP(hRes, authedReq("POST", "/v1/orchestration/handoff", []byte(`{
		"graph_id":"`+planned.GraphID+`",
		"task_id":"TSK-HND-1",
		"to_device":"linux-laptop",
		"base_revision":"rev-100",
		"verified_node_id":"N1",
		"proposal_summary":"Ready to apply patch"
	}`)))
	if hRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 handoff receipt, got %d (%s)", hRes.Code, hRes.Body.String())
	}
	var receipt struct {
		ReceiptID string `json:"receipt_id"`
	}
	_ = json.Unmarshal(hRes.Body.Bytes(), &receipt)

	driftRes := httptest.NewRecorder()
	srv.ServeHTTP(driftRes, authedReq("POST", "/v1/orchestration/handoff/"+receipt.ReceiptID+"/resume", []byte(`{"local_revision":"rev-105","owner_reviewed_diff":false}`)))
	if driftRes.Code != http.StatusConflict || !strings.Contains(driftRes.Body.String(), `"comparison_required":true`) {
		t.Fatalf("expected 409 comparison_required=true on revision drift, got %d (%s)", driftRes.Code, driftRes.Body.String())
	}
}
