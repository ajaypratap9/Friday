package httpapi_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ajay/friday/internal/httpapi"
)

func TestOTARuntimeAPKPublishAndWebhook(t *testing.T) {
	srv, _, _ := setupHTTPTest(t)
	srv.SetArtifactsDir(filepath.Join(t.TempDir(), "artifacts"))
	t.Setenv("FRIDAY_UPDATE_SECRET", "ota-ci-secret-123")
	t.Setenv("FRIDAY_GITHUB_WEBHOOK_SECRET", "gh-hook-secret-456")

	srv.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
		Owner:       "team:teammate",
		DisplayName: "FRIDAY Teammate",
		Username:    "teammate",
		Role:        "teammate",
		AccessToken: "team-tok-ota",
	})

	// 1. Empty state -> available=false
	emptyRec := httptest.NewRecorder()
	srv.ServeHTTP(emptyRec, authedReq("GET", "/v1/updates/apk/latest?flavor=admin", nil))
	if emptyRec.Code != http.StatusOK || !strings.Contains(emptyRec.Body.String(), `"available":false`) {
		t.Fatalf("expected available=false initially, got %d %s", emptyRec.Code, emptyRec.Body.String())
	}

	// 2. Teammate denied publish (403) and denied admin runtime edit (403)
	tmPub := httptest.NewRecorder()
	srv.ServeHTTP(tmPub, authedWithToken("POST", "/v1/updates/admin/publish", []byte("PK\x03\x04dummy"), "team-tok-ota"))
	if tmPub.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for teammate publish, got %d", tmPub.Code)
	}
	tmRun := httptest.NewRecorder()
	srv.ServeHTTP(tmRun, authedWithToken("PUT", "/v1/updates/runtime", []byte(`{"banner_text":"hi"}`), "team-tok-ota"))
	if tmRun.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for teammate runtime PUT, got %d", tmRun.Code)
	}

	// 3. Publish admin APK via CI update secret multipart upload
	fakeAdminAPK := append([]byte("PK\x03\x04"), bytes.Repeat([]byte("ADMIN_APK_BYTE"), 64)...)
	sum := sha256.Sum256(fakeAdminAPK)
	expectedSHA := hex.EncodeToString(sum[:])

	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("flavor", "admin")
	_ = mw.WriteField("version_code", "42")
	_ = mw.WriteField("version_name", "0.8.42")
	_ = mw.WriteField("release_notes", "Auto-update build 42")
	fw, _ := mw.CreateFormFile("file", "app-admin-debug.apk")
	_, _ = fw.Write(fakeAdminAPK)
	_ = mw.Close()

	pubReq := httptest.NewRequest("POST", "/v1/updates/admin/publish", &mpBuf)
	pubReq.Header.Set("Content-Type", mw.FormDataContentType())
	pubReq.Header.Set("X-Friday-Update-Key", "ota-ci-secret-123")
	pubRec := httptest.NewRecorder()
	srv.ServeHTTP(pubRec, pubReq)
	if pubRec.Code != http.StatusCreated || !strings.Contains(pubRec.Body.String(), expectedSHA) {
		t.Fatalf("publish failed: %d %s", pubRec.Code, pubRec.Body.String())
	}

	// 4. Admin checks latest & downloads APK cleanly; teammate forbidden from admin flavor
	latestRec := httptest.NewRecorder()
	srv.ServeHTTP(latestRec, authedReq("GET", "/v1/updates/apk/latest?flavor=admin", nil))
	if latestRec.Code != http.StatusOK || !strings.Contains(latestRec.Body.String(), `"version_code":42`) {
		t.Fatalf("latest mismatch: %d %s", latestRec.Code, latestRec.Body.String())
	}
	dlRec := httptest.NewRecorder()
	srv.ServeHTTP(dlRec, authedReq("GET", "/v1/updates/apk/download/admin", nil))
	if dlRec.Code != http.StatusOK || !bytes.Equal(dlRec.Body.Bytes(), fakeAdminAPK) {
		t.Fatalf("downloaded bytes mismatch: %d len=%d", dlRec.Code, dlRec.Body.Len())
	}
	tmAdm := httptest.NewRecorder()
	srv.ServeHTTP(tmAdm, authedWithToken("GET", "/v1/updates/apk/download/admin", nil, "team-tok-ota"))
	if tmAdm.Code != http.StatusForbidden {
		t.Fatalf("expected teammate 403 on admin APK download, got %d", tmAdm.Code)
	}

	// 5. Runtime config update visible to both admin and teammate
	putRun := httptest.NewRecorder()
	srv.ServeHTTP(putRun, authedReq("PUT", "/v1/updates/runtime", []byte(`{"assistant_greeting":"Welcome back Ajay","banner_text":"VPS Live"}`)))
	if putRun.Code != http.StatusOK {
		t.Fatalf("PUT runtime failed: %d %s", putRun.Code, putRun.Body.String())
	}
	getRun := httptest.NewRecorder()
	srv.ServeHTTP(getRun, authedWithToken("GET", "/v1/updates/runtime", nil, "team-tok-ota"))
	if getRun.Code != http.StatusOK || !strings.Contains(getRun.Body.String(), `"banner_text":"VPS Live"`) {
		t.Fatalf("teammate runtime GET mismatch: %d %s", getRun.Code, getRun.Body.String())
	}

	// 6. GitHub webhook rejects bad HMAC and accepts valid HMAC
	hookBody := []byte(`{"ref":"refs/heads/main","after":"abc123def456"}`)
	badHook := httptest.NewRequest("POST", "/v1/updates/github-webhook", bytes.NewReader(hookBody))
	badHook.Header.Set("X-Hub-Signature-256", "sha256=deadbeef")
	badRec := httptest.NewRecorder()
	srv.ServeHTTP(badRec, badHook)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad webhook sig, got %d", badRec.Code)
	}

	mac := hmac.New(sha256.New, []byte("gh-hook-secret-456"))
	_, _ = mac.Write(hookBody)
	goodSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	goodHook := httptest.NewRequest("POST", "/v1/updates/github-webhook", bytes.NewReader(hookBody))
	goodHook.Header.Set("X-Hub-Signature-256", goodSig)
	goodRec := httptest.NewRecorder()
	srv.ServeHTTP(goodRec, goodHook)
	if goodRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid webhook, got %d %s", goodRec.Code, goodRec.Body.String())
	}
	var hookResp map[string]any
	_ = json.Unmarshal(goodRec.Body.Bytes(), &hookResp)
	if hookResp["commit"] != "abc123def456" {
		t.Fatalf("unexpected webhook commit response: %v", hookResp)
	}
}
