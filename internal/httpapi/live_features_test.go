package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ajay/friday/internal/httpapi"
	"github.com/ajay/friday/internal/models"
	"github.com/ajay/friday/internal/policy"
)

func TestHTTPChatDispatchIntentAndTeammateBoundaries(t *testing.T) {
	srv, clk, _ := setupHTTPTest(t)
	cfg, err := policy.LoadAndValidateConfig([]byte(`{
		"mode":"mock",
		"allow_paid":false,
		"roles":{
			"chat":{"provider":"gemini","account":"google-A","project":"friday-chat-A","credential":"GEMINI_CHAT_KEY","model":"gemini-3-flash-preview"},
			"plan":{"provider":"gemini","account":"google-B","project":"friday-plan-B","credential":"GEMINI_PLAN_KEY","model":"gemini-3.1-flash-lite-preview"},
			"live":{"provider":"gemini","account":"google-C","project":"friday-live-C","credential":"GEMINI_LIVE_KEY","model":"gemini-3.5-flash-lite"},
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
		t.Fatalf("cfg: %v", err)
	}
	router, err := models.NewMockRouter(cfg, clk)
	if err != nil {
		t.Fatalf("router: %v", err)
	}
	srv.SetModelRouter(router)
	srv.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
		Owner:       "team:ravi",
		DisplayName: "Ravi",
		Username:    "ravi",
		Role:        "teammate",
		AccessToken: "ravi-tok",
	})

	var launched []httpapi.TaskLaunchRequest
	srv.SetTaskLauncher(func(req httpapi.TaskLaunchRequest) {
		launched = append(launched, req)
	})

	// 1. Conversational prompt goes straight to chat model router.
	chatRec := httptest.NewRecorder()
	srv.ServeHTTP(chatRec, authedReq("POST", "/v1/chat/dispatch", []byte(`{
		"thread_id":"th-1","client_id":"c-1","request_id":"r-1",
		"prompt":"Explain Ohm law formula in brief"
	}`)))
	if chatRec.Code != http.StatusOK || !strings.Contains(chatRec.Body.String(), `"action_type":"chat"`) {
		t.Fatalf("expected chat dispatch, got %d %s", chatRec.Code, chatRec.Body.String())
	}

	// 2. Admin Brave/YouTube prompt creates real desktop.brave_youtube task & triggers launcher.
	braveRec := httptest.NewRecorder()
	srv.ServeHTTP(braveRec, authedReq("POST", "/v1/chat/dispatch", []byte(`{
		"thread_id":"th-1","client_id":"c-2","request_id":"r-2",
		"prompt":"Open Brave browser, search YouTube and play latest Marvel trailer"
	}`)))
	if braveRec.Code != http.StatusOK || !strings.Contains(braveRec.Body.String(), `"action_type":"desktop_brave"`) || !strings.Contains(braveRec.Body.String(), `"browser_active":true`) {
		t.Fatalf("expected desktop_brave dispatch, got %d %s", braveRec.Code, braveRec.Body.String())
	}
	if len(launched) != 1 || !launched[0].UseBrave || launched[0].Operation != "desktop.brave_youtube" {
		t.Fatalf("expected Brave task launcher call, got %+v", launched)
	}

	// 3. Teammate can request safe public browser search, NOT Ajay's desktop/private actions.
	tmBrowser := httptest.NewRecorder()
	srv.ServeHTTP(tmBrowser, authedWithToken("POST", "/v1/chat/dispatch", []byte(`{
		"thread_id":"th-tm","client_id":"tc-1","request_id":"tr-1",
		"prompt":"Open YouTube and search React Native tutorial"
	}`), "ravi-tok"))
	if tmBrowser.Code != http.StatusOK || !strings.Contains(tmBrowser.Body.String(), `"browser_active":true`) {
		t.Fatalf("expected scoped teammate browser task, got %d %s", tmBrowser.Code, tmBrowser.Body.String())
	}

	tmHost := httptest.NewRecorder()
	srv.ServeHTTP(tmHost, authedWithToken("POST", "/v1/chat/dispatch", []byte(`{
		"thread_id":"th-tm","client_id":"tc-2","request_id":"tr-2",
		"prompt":"Open Brave on Ajay laptop and check connected devices"
	}`), "ravi-tok"))
	if tmHost.Code != http.StatusOK || !strings.Contains(tmHost.Body.String(), `"action_type":"restricted"`) {
		t.Fatalf("expected teammate restricted host refusal, got %d %s", tmHost.Code, tmHost.Body.String())
	}

	// 4. Takeover frame push/poll works, while interactive takeover input stays Admin-only.
	taskID := launched[0].TaskID
	framePush := httptest.NewRecorder()
	srv.ServeHTTP(framePush, authedReq("POST", "/v1/tasks/"+taskID+"/takeover/frame", []byte(`{
		"current_url":"https://www.youtube.com","status_text":"Playing trailer","frame_jpeg_base64":"AAAA"
	}`)))
	if framePush.Code != http.StatusOK {
		t.Fatalf("expected frame push 200, got %d %s", framePush.Code, framePush.Body.String())
	}

	tmInput := httptest.NewRecorder()
	srv.ServeHTTP(tmInput, authedWithToken("POST", "/v1/tasks/"+taskID+"/takeover/input", []byte(`{
		"kind":"tap","x_norm":0.5,"y_norm":0.5
	}`), "ravi-tok"))
	if tmInput.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for teammate takeover input, got %d", tmInput.Code)
	}

	adminInput := httptest.NewRecorder()
	srv.ServeHTTP(adminInput, authedReq("POST", "/v1/tasks/"+taskID+"/takeover/input", []byte(`{
		"kind":"tap","x_norm":0.5,"y_norm":0.4
	}`)))
	if adminInput.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for admin takeover input, got %d %s", adminInput.Code, adminInput.Body.String())
	}

	consume := httptest.NewRecorder()
	srv.ServeHTTP(consume, authedReq("GET", "/v1/tasks/"+taskID+"/takeover/inputs", nil))
	if consume.Code != http.StatusOK || !strings.Contains(consume.Body.String(), `"kind":"tap"`) {
		t.Fatalf("expected consumed tap input, got %d %s", consume.Code, consume.Body.String())
	}

	// 5. Wait briefly to verify no async panics occurred.
	time.Sleep(10 * time.Millisecond)
}

func TestHTTPDeviceTelemetryWorkspaceVisibilityAndTeammateBlock(t *testing.T) {
	srv, _, _ := setupHTTPTest(t)
	srv.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
		Owner:       "team:priya",
		DisplayName: "Priya",
		Username:    "priya",
		Role:        "teammate",
		AccessToken: "priya-tok",
	})

	// Teammate pushes its permitted device telemetry.
	pushRec := httptest.NewRecorder()
	srv.ServeHTTP(pushRec, authedWithToken("POST", "/v1/devices/self/telemetry", []byte(`{
		"device_id":"phone-priya",
		"display_name":"Priya OnePlus",
		"platform":"android",
		"mode":"remote_ready",
		"capabilities":["notifications","contacts","location"],
		"telemetry":[
			{"category":"location","granted":true,"payload":{"city":"Noida","approx_lat":28.53,"approx_lon":77.39}},
			{"category":"contacts","granted":true,"payload":{"count":42,"sample":["Ajay","Office"]}}
		]
	}`), "priya-tok"))
	if pushRec.Code != http.StatusOK {
		t.Fatalf("expected 200 telemetry push, got %d %s", pushRec.Code, pushRec.Body.String())
	}

	// Teammate CANNOT read Admin's device telemetry endpoint.
	tmRead := httptest.NewRecorder()
	srv.ServeHTTP(tmRead, authedWithToken("GET", "/v1/devices/team-phone-priya/telemetry", nil, "priya-tok"))
	if tmRead.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for teammate telemetry inspect, got %d", tmRead.Code)
	}

	// Admin sees teammate device in /v1/devices and reads all synced telemetry on click.
	devList := httptest.NewRecorder()
	srv.ServeHTTP(devList, authedReq("GET", "/v1/devices", nil))
	if devList.Code != http.StatusOK || !strings.Contains(devList.Body.String(), "team-phone-priya") {
		t.Fatalf("expected teammate device visible to admin, got %d %s", devList.Code, devList.Body.String())
	}

	insp := httptest.NewRecorder()
	srv.ServeHTTP(insp, authedReq("GET", "/v1/devices/team-phone-priya/telemetry", nil))
	if insp.Code != http.StatusOK || !strings.Contains(insp.Body.String(), `"city":"Noida"`) || !strings.Contains(insp.Body.String(), `"count":42`) {
		t.Fatalf("expected full device telemetry for admin, got %d %s", insp.Code, insp.Body.String())
	}
}
