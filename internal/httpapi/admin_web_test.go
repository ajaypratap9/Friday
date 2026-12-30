package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ajay/friday/internal/httpapi"
)

func TestAdminWebDashboardRoutesHeadersAndSecurity(t *testing.T) {
	srv, _, st := setupHTTPTest(t)
	ctx := t.Context()
	if err := st.EnsureOwner(ctx, "team:devkumar", "Dev Kumar"); err != nil {
		t.Fatalf("ensure dev: %v", err)
	}
	srv.SetAdminLoginConfig(httpapi.AdminLoginConfig{
		Owner:       "test-owner",
		DisplayName: "Ajay",
		Username:    "ajaypratap",
		Password:    "AdminUnit#1",
		Role:        "admin",
		AccessToken: "test-bearer-secret",
	})
	srv.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
		Owner:       "team:devkumar",
		DisplayName: "Dev Kumar",
		Username:    "devkumar",
		Password:    "TeamUnit#1",
		Role:        "teammate",
		AccessToken: "dev-tok-1",
	})

	for _, path := range []string{"/admin", "/admin/"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s expected 200, got %d", path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
			t.Fatalf("%s unexpected Content-Type: %s", path, ct)
		}
		if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
			t.Fatalf("%s missing CSP: %s", path, csp)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("%s unexpected Cache-Control: %s", path, cc)
		}
		if !strings.Contains(rec.Body.String(), "FRIDAY Admin") {
			t.Fatalf("%s missing dashboard shell", path)
		}
	}

	jsRec := httptest.NewRecorder()
	srv.ServeHTTP(jsRec, httptest.NewRequest("GET", "/admin/assets/app.js", nil))
	if jsRec.Code != http.StatusOK || !strings.Contains(jsRec.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("app.js failed: %d %s", jsRec.Code, jsRec.Header().Get("Content-Type"))
	}
	js := jsRec.Body.String()
	for _, banned := range []string{"innerHTML", "outerHTML", "document.write", "eval(", "localStorage"} {
		if strings.Contains(js, banned) {
			t.Fatalf("app.js must not contain %q", banned)
		}
	}

	cssRec := httptest.NewRecorder()
	srv.ServeHTTP(cssRec, httptest.NewRequest("GET", "/admin/assets/app.css", nil))
	if cssRec.Code != http.StatusOK || !strings.Contains(cssRec.Header().Get("Content-Type"), "text/css") {
		t.Fatalf("app.css failed: %d %s", cssRec.Code, cssRec.Header().Get("Content-Type"))
	}

	for _, bad := range []string{"/admin/assets/unknown.txt", "/admin/assets/..%2Fadmin_web.go"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest("GET", bad, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("bad asset %s expected 404, got %d", bad, rec.Code)
		}
	}

	// Verify admin-only APIs used by /admin continue rejecting teammate credentials.
	for _, ep := range []struct{ method, path string }{
		{"GET", "/v1/devices"},
		{"GET", "/v1/users/scopes"},
		{"DELETE", "/v1/chats/wipe"},
	} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, authedWithToken(ep.method, ep.path, nil, "dev-tok-1"))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("teammate %s %s expected 403, got %d", ep.method, ep.path, rec.Code)
		}
	}
}
