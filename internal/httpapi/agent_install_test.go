package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCrossOSAgentInstallEndpoints(t *testing.T) {
	srv, _, _ := setupHTTPTest(t)

	for _, path := range []string{"/install", "/install.sh"} {
		req := httptest.NewRequest("GET", path, nil)
		req.Host = "43.204.217.190:18443"
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s expected 200, got %d", path, rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "https://43.204.217.190:18443") || !strings.Contains(body, "uname -s") {
			t.Fatalf("%s missing origin or OS detection", path)
		}
		if strings.Contains(body, "__FRIDAY_SERVER_URL__") {
			t.Fatalf("%s left placeholder unreplaced", path)
		}
	}

	psReq := httptest.NewRequest("GET", "/install.ps1", nil)
	psReq.Host = "43.204.217.190:18443"
	psRec := httptest.NewRecorder()
	srv.ServeHTTP(psRec, psReq)
	if psRec.Code != http.StatusOK || !strings.Contains(psRec.Body.String(), "OSArchitecture") || !strings.Contains(psRec.Body.String(), "https://43.204.217.190:18443") {
		t.Fatalf("install.ps1 failed: %d", psRec.Code)
	}

	agRec := httptest.NewRecorder()
	srv.ServeHTTP(agRec, httptest.NewRequest("GET", "/install/agent.py", nil))
	if agRec.Code != http.StatusOK || !strings.Contains(agRec.Body.String(), "class FridayAgent") {
		t.Fatalf("install/agent.py failed: %d", agRec.Code)
	}
}
