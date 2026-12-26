package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ajay/friday/internal/httpapi"
)

func TestMultiAccountCredentialsAndTargetedCalls(t *testing.T) {
	srv, _, st := setupHTTPTest(t)
	ctx := t.Context()

	if err := st.EnsureOwner(ctx, "team:devkumar", "Dev Kumar"); err != nil {
		t.Fatalf("ensure devkumar: %v", err)
	}
	if err := st.EnsureOwner(ctx, "team:akshaypratap", "Akshay"); err != nil {
		t.Fatalf("ensure akshaypratap: %v", err)
	}

	srv.SetAdminLoginConfig(httpapi.AdminLoginConfig{
		Owner:       "test-owner",
		DisplayName: "Ajay",
		Username:    "ajaypratap",
		Password:    "UnitTestAdminPass#99",
		Role:        "admin",
		AccessToken: "test-bearer-secret",
	})
	srv.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
		Owner:       "team:devkumar",
		DisplayName: "Dev Kumar",
		Username:    "devkumar",
		Password:    "UnitTestTeamPass#99",
		Role:        "teammate",
		AccessToken: "devkumar-tok",
	})
	srv.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
		Owner:       "team:akshaypratap",
		DisplayName: "Akshay",
		Username:    "akshaypratap",
		Password:    "UnitTestTeamPass#99",
		Role:        "teammate",
		AccessToken: "akshay-tok",
	})

	loginAndCheck := func(user, pass, expectedRole, expectedName string) {
		rec := httptest.NewRecorder()
		body := `{"username":"` + user + `","password":"` + pass + `"}`
		srv.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/auth/login", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("login failed for %s: %d %s", user, rec.Code, rec.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if out["role"] != expectedRole || out["display_name"] != expectedName {
			t.Fatalf("unexpected login payload for %s: %v", user, out)
		}
	}

	loginAndCheck("ajaypratap", "UnitTestAdminPass#99", "admin", "Ajay")
	loginAndCheck("devkumar", "UnitTestTeamPass#99", "teammate", "Dev Kumar")
	loginAndCheck("akshaypratap", "UnitTestTeamPass#99", "teammate", "Akshay")

	badRec := httptest.NewRecorder()
	srv.ServeHTTP(badRec, httptest.NewRequest("POST", "/v1/auth/login", strings.NewReader(`{"username":"devkumar","password":"wrong"}`)))
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong password, got %d", badRec.Code)
	}

	// Admin calls Dev Kumar via natural prompt -> pending call reaches Dev Kumar ONLY, NOT Akshay
	callDev := httptest.NewRecorder()
	srv.ServeHTTP(callDev, authedReq("POST", "/v1/chat/dispatch", []byte(`{"prompt":"friday devkumar ko call karo"}`)))
	if callDev.Code != http.StatusOK || !strings.Contains(callDev.Body.String(), `"target_owner":"team:devkumar"`) {
		t.Fatalf("expected call routed to team:devkumar, got %d %s", callDev.Code, callDev.Body.String())
	}

	devPending := httptest.NewRecorder()
	srv.ServeHTTP(devPending, authedWithToken("GET", "/v1/calls/pending", nil, "devkumar-tok"))
	if devPending.Code != http.StatusOK || !strings.Contains(devPending.Body.String(), `"CAL-`) {
		t.Fatalf("expected pending call for devkumar, got %d %s", devPending.Code, devPending.Body.String())
	}

	akshayPending := httptest.NewRecorder()
	srv.ServeHTTP(akshayPending, authedWithToken("GET", "/v1/calls/pending", nil, "akshay-tok"))
	if akshayPending.Code != http.StatusOK || strings.Contains(akshayPending.Body.String(), `"CAL-`) {
		t.Fatalf("akshay must not see devkumar call: %s", akshayPending.Body.String())
	}

	// Extract call ID and verify Dev Kumar can pick up (accept) the call
	var pendingPayload struct {
		PendingCalls []struct {
			CallID string `json:"call_id"`
		} `json:"pending_calls"`
	}
	_ = json.Unmarshal(devPending.Body.Bytes(), &pendingPayload)
	cid := pendingPayload.PendingCalls[0].CallID
	accRec := httptest.NewRecorder()
	srv.ServeHTTP(accRec, authedWithToken("POST", "/v1/calls/"+cid+"/accept", []byte(`{"device_id":"team-oneplus-dev","video_consent":false}`), "devkumar-tok"))
	if accRec.Code != http.StatusOK || !strings.Contains(accRec.Body.String(), `"state":"claimed"`) {
		t.Fatalf("expected teammate accept call to claim, got %d %s", accRec.Code, accRec.Body.String())
	}

	// Admin calls self ("mujhe call karo") -> pending call arrives on admin account
	callSelf := httptest.NewRecorder()
	srv.ServeHTTP(callSelf, authedReq("POST", "/v1/chat/dispatch", []byte(`{"prompt":"friday mujhe call karo"}`)))
	if callSelf.Code != http.StatusOK || !strings.Contains(callSelf.Body.String(), `"target_owner":"test-owner"`) {
		t.Fatalf("expected self call on test-owner, got %d %s", callSelf.Code, callSelf.Body.String())
	}
	adminPending := httptest.NewRecorder()
	srv.ServeHTTP(adminPending, authedReq("GET", "/v1/calls/pending", nil))
	if adminPending.Code != http.StatusOK || !strings.Contains(adminPending.Body.String(), `"CAL-`) {
		t.Fatalf("expected pending call for admin, got %d %s", adminPending.Code, adminPending.Body.String())
	}

	// Admin calls BOTH Akshay and Dev ("akshay ya dev ko call lagao") -> BOTH pending lists receive distinct invites with server_now_utc
	callBoth := httptest.NewRecorder()
	srv.ServeHTTP(callBoth, authedReq("POST", "/v1/chat/dispatch", []byte(`{"prompt":"akshay ya dev ko call lagao"}`)))
	if callBoth.Code != http.StatusOK || !strings.Contains(callBoth.Body.String(), `"call_invites"`) {
		t.Fatalf("expected multi-target call_invites, got %d %s", callBoth.Code, callBoth.Body.String())
	}
	akshayPending2 := httptest.NewRecorder()
	srv.ServeHTTP(akshayPending2, authedWithToken("GET", "/v1/calls/pending", nil, "akshay-tok"))
	if akshayPending2.Code != http.StatusOK ||
		!strings.Contains(akshayPending2.Body.String(), `"CAL-`) ||
		!strings.Contains(akshayPending2.Body.String(), `"server_now_utc":`) {
		t.Fatalf("expected pending call + server_now_utc for akshay, got %d %s", akshayPending2.Code, akshayPending2.Body.String())
	}
	devPending2 := httptest.NewRecorder()
	srv.ServeHTTP(devPending2, authedWithToken("GET", "/v1/calls/pending", nil, "devkumar-tok"))
	if devPending2.Code != http.StatusOK || !strings.Contains(devPending2.Body.String(), `"CAL-`) {
		t.Fatalf("expected pending call for devkumar, got %d %s", devPending2.Code, devPending2.Body.String())
	}

	// Past-call history question ("kal dev se kya baat hui thi?") MUST route to chat (503 ROUTER_NOT_CONFIGURED without router, never call/relay!)
	pastCheck := httptest.NewRecorder()
	srv.ServeHTTP(pastCheck, authedReq("POST", "/v1/chat/dispatch", []byte(`{"prompt":"kal dev se kya baat hui thi?"}`)))
	if (pastCheck.Code != http.StatusOK && !strings.Contains(pastCheck.Body.String(), `"ROUTER_NOT_CONFIGURED"`)) ||
		strings.Contains(pastCheck.Body.String(), `"action_type":"proactive_call"`) ||
		strings.Contains(pastCheck.Body.String(), `"action_type":"relay_call"`) ||
		strings.Contains(pastCheck.Body.String(), `"CAL-`) {
		t.Fatalf("expected past conversation question to stay chat, got %d %s", pastCheck.Code, pastCheck.Body.String())
	}
}
