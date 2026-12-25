package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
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
	if braveRec.Code != http.StatusOK || !strings.Contains(braveRec.Body.String(), `"action_type":"desktop_vision"`) || !strings.Contains(braveRec.Body.String(), `"browser_active":true`) {
		t.Fatalf("expected desktop_vision dispatch, got %d %s", braveRec.Code, braveRec.Body.String())
	}
	if len(launched) != 1 || launched[0].Operation != "desktop.vision_agent" {
		t.Fatalf("expected desktop.vision_agent launcher call, got %+v", launched)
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

	// Extended browser takeover inputs (scroll_up / refresh) enqueue cleanly.
	for _, kind := range []string{"scroll_up", "refresh"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, authedReq("POST", "/v1/tasks/"+taskID+"/takeover/input", []byte(`{"kind":"`+kind+`","y_norm":0.6}`)))
		if rec.Code != http.StatusAccepted {
			t.Fatalf("expected 202 for takeover kind %s, got %d %s", kind, rec.Code, rec.Body.String())
		}
	}

	// Private session does not persist user or AI messages into chat storage.
	priv := httptest.NewRecorder()
	srv.ServeHTTP(priv, authedReq("POST", "/v1/chat/dispatch", []byte(`{
		"thread_id":"thread-priv-1","client_id":"priv-c1","prompt":"temporary secret note","private_session":true
	}`)))
	if priv.Code != http.StatusOK {
		t.Fatalf("expected 200 for private session dispatch, got %d %s", priv.Code, priv.Body.String())
	}
	snapPriv := httptest.NewRecorder()
	srv.ServeHTTP(snapPriv, authedReq("GET", "/v1/snapshot", nil))
	if strings.Contains(snapPriv.Body.String(), "temporary secret note") {
		t.Fatalf("private_session must NOT persist chat message to snapshot: %s", snapPriv.Body.String())
	}

	// Voice call tool execution: Admin succeeds across desktop/browser/memory, Teammate denied on PC & devices.
	adminScopes := httpapi.DefaultScopesForRole("admin")
	deskTool := srv.ExecuteLiveToolCall(t.Context(), "ajay", "admin", adminScopes, "run_desktop_task", map[string]any{
		"goal": "Open YouTube in Brave",
	})
	if ok, _ := deskTool["ok"].(bool); !ok {
		t.Fatalf("expected Admin desktop voice tool success, got %v", deskTool)
	}
	teamScopes := httpapi.DefaultScopesForRole("teammate")
	deniedDesk := srv.ExecuteLiveToolCall(t.Context(), "team:ravi", "teammate", teamScopes, "run_desktop_task", map[string]any{
		"goal": "Open laptop browser",
	})
	if ok, _ := deniedDesk["ok"].(bool); ok {
		t.Fatalf("expected teammate denied on desktop voice tool, got %v", deniedDesk)
	}
	deniedDev := srv.ExecuteLiveToolCall(t.Context(), "team:ravi", "teammate", teamScopes, "list_connected_devices", map[string]any{})
	if ok, _ := deniedDev["ok"].(bool); ok {
		t.Fatalf("expected teammate denied on device telemetry voice tool, got %v", deniedDev)
	}

	// Multi-turn image attachment follow-up preserves prior visual analysis & context items in next turn.
	attTurn1 := httptest.NewRecorder()
	srv.ServeHTTP(attTurn1, authedReq("POST", "/v1/chat/dispatch", []byte(`{
		"thread_id":"th-img-1","client_id":"img-c1","prompt":"yeh screenshot me kya likha hai?",
		"attachments":[{"name":"receipt.jpg","mime_type":"image/jpeg","base64_data":"AAAA"}]
	}`)))
	if attTurn1.Code != http.StatusOK {
		t.Fatalf("expected 200 on attachment turn 1, got %d %s", attTurn1.Code, attTurn1.Body.String())
	}
	attTurn2 := httptest.NewRecorder()
	srv.ServeHTTP(attTurn2, authedReq("POST", "/v1/chat/dispatch", []byte(`{
		"thread_id":"th-img-1","client_id":"img-c2","prompt":"uss image me jo receipt thi uske baare me firse batao"
	}`)))
	if attTurn2.Code != http.StatusOK {
		t.Fatalf("expected 200 on follow-up turn 2, got %d %s", attTurn2.Code, attTurn2.Body.String())
	}
	memListRec := httptest.NewRecorder()
	srv.ServeHTTP(memListRec, authedReq("GET", "/v1/memory?query=receipt.jpg", nil))
	if memListRec.Code != http.StatusOK || !strings.Contains(memListRec.Body.String(), "receipt.jpg") {
		t.Fatalf("expected durable memory entry for shared attachment, got %d %s", memListRec.Code, memListRec.Body.String())
	}

	// ClaimNextStep target filter + takeover active_input round-trip.
	taskRec := httptest.NewRecorder()
	reqTask := authedReq("POST", "/v1/tasks", []byte(`{"operation":"desktop.vision_agent","target":"desktop-linux","revision":"v1","payload":{"prompt":"open calculator"}}`))
	reqTask.Header.Set("Idempotency-Key", "idem-claim-filter-1")
	srv.ServeHTTP(taskRec, reqTask)
	if taskRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 task create, got %d %s", taskRec.Code, taskRec.Body.String())
	}
	wrongClaim := httptest.NewRecorder()
	srv.ServeHTTP(wrongClaim, authedReq("POST", "/v1/steps/claim", []byte(`{"worker":"cloud-worker-01","target":"cloud-worker-01","lease_seconds":60}`)))
	if wrongClaim.Code != http.StatusNoContent {
		t.Fatalf("expected 204 when wrong target tries claiming desktop-linux step, got %d %s", wrongClaim.Code, wrongClaim.Body.String())
	}
	deskClaim := httptest.NewRecorder()
	srv.ServeHTTP(deskClaim, authedReq("POST", "/v1/steps/claim", []byte(`{"worker":"desktop-linux","target":"desktop-linux","lease_seconds":60}`)))
	if deskClaim.Code != http.StatusOK || !strings.Contains(deskClaim.Body.String(), `"target":"desktop-linux"`) {
		t.Fatalf("expected 200 claim by desktop-linux, got %d %s", deskClaim.Code, deskClaim.Body.String())
	}

	activeInFrame := httptest.NewRecorder()
	srv.ServeHTTP(activeInFrame, authedReq("POST", "/v1/tasks/"+taskID+"/takeover/frame", []byte(`{
		"current_url":"https://duckduckgo.com","status_text":"Input active","active_input":true
	}`)))
	if activeInFrame.Code != http.StatusOK {
		t.Fatalf("expected 200 frame with active_input, got %d %s", activeInFrame.Code, activeInFrame.Body.String())
	}
	getFrameRec := httptest.NewRecorder()
	srv.ServeHTTP(getFrameRec, authedReq("GET", "/v1/tasks/"+taskID+"/takeover/frame", nil))
	if !strings.Contains(getFrameRec.Body.String(), `"active_input":true`) {
		t.Fatalf("expected active_input=true in takeover frame, got %s", getFrameRec.Body.String())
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

func TestHTTPUserScopesGalleryPaginationUtilityCommandsAndProactiveCall(t *testing.T) {
	srv, _, _ := setupHTTPTest(t)
	srv.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
		Owner:       "team:aman",
		DisplayName: "Aman",
		Username:    "aman",
		Role:        "teammate",
		AccessToken: "aman-tok",
	})

	// 1. Admin customizes Aman's per-user scopes dynamically.
	putScope := httptest.NewRecorder()
	srv.ServeHTTP(putScope, authedReq("PUT", "/v1/users/scopes", []byte(`{
		"username":"aman",
		"scopes":{"can_chat":true,"can_call":true,"can_browser_task":false,"can_desktop_control":false,"can_memory":false,"can_devices":false,"can_takeover":false,"can_proactive_notify":true}
	}`)))
	if putScope.Code != http.StatusOK || !strings.Contains(putScope.Body.String(), `"can_browser_task":false`) {
		t.Fatalf("expected custom user scopes update, got %d %s", putScope.Code, putScope.Body.String())
	}
	amanScopes := httptest.NewRecorder()
	srv.ServeHTTP(amanScopes, authedWithToken("GET", "/v1/auth/scopes", nil, "aman-tok"))
	if amanScopes.Code != http.StatusOK || !strings.Contains(amanScopes.Body.String(), `"can_browser_task":false`) {
		t.Fatalf("expected aman scopes reflect update, got %d %s", amanScopes.Code, amanScopes.Body.String())
	}

	// 2. Teammate device registers & uploads 45 gallery photos; Admin paginates 30 + Load More (15).
	srv.ServeHTTP(httptest.NewRecorder(), authedWithToken("POST", "/v1/devices/self/telemetry", []byte(`{
		"device_id":"phone-aman","display_name":"Aman Phone","platform":"android","mode":"remote_ready","capabilities":["gallery"],"telemetry":[]
	}`), "aman-tok"))

	itemsBuilder := strings.Builder{}
	itemsBuilder.WriteString(`{"device_id":"phone-aman","total":45,"items":[`)
	for i := 0; i < 45; i++ {
		if i > 0 {
			itemsBuilder.WriteByte(',')
		}
		itemsBuilder.WriteString(`{"index":` + strconv.Itoa(i) + `,"filename":"IMG_` + strconv.Itoa(i) + `.jpg","thumb_base64":"AAAA"}`)
	}
	itemsBuilder.WriteString(`]}`)
	upGal := httptest.NewRecorder()
	srv.ServeHTTP(upGal, authedWithToken("POST", "/v1/devices/self/gallery", []byte(itemsBuilder.String()), "aman-tok"))
	if upGal.Code != http.StatusOK {
		t.Fatalf("expected 200 gallery upload, got %d %s", upGal.Code, upGal.Body.String())
	}

	page1 := httptest.NewRecorder()
	srv.ServeHTTP(page1, authedReq("GET", "/v1/devices/team-phone-aman/gallery?offset=0&limit=30", nil))
	if page1.Code != http.StatusOK || !strings.Contains(page1.Body.String(), `"has_more":true`) || !strings.Contains(page1.Body.String(), `"total":45`) {
		t.Fatalf("expected first 30 gallery page with has_more=true, got %d %s", page1.Code, page1.Body.String())
	}
	page2 := httptest.NewRecorder()
	srv.ServeHTTP(page2, authedReq("GET", "/v1/devices/team-phone-aman/gallery?offset=30&limit=30", nil))
	if page2.Code != http.StatusOK || !strings.Contains(page2.Body.String(), `"has_more":false`) || !strings.Contains(page2.Body.String(), `"IMG_44.jpg"`) {
		t.Fatalf("expected remaining 15 gallery page, got %d %s", page2.Code, page2.Body.String())
	}

	// 3. Utility control command flow.
	cmdCreate := httptest.NewRecorder()
	srv.ServeHTTP(cmdCreate, authedReq("POST", "/v1/devices/team-phone-aman/commands", []byte(`{"command":"location_ping"}`)))
	if cmdCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201 utility command, got %d %s", cmdCreate.Code, cmdCreate.Body.String())
	}
	cmdPoll := httptest.NewRecorder()
	srv.ServeHTTP(cmdPoll, authedWithToken("GET", "/v1/devices/self/commands?device_id=phone-aman", nil, "aman-tok"))
	if cmdPoll.Code != http.StatusOK || !strings.Contains(cmdPoll.Body.String(), `"location_ping"`) {
		t.Fatalf("expected polled location_ping command, got %d %s", cmdPoll.Code, cmdPoll.Body.String())
	}

	// 3b. Verify pre-prefixed teammate device_id (`team-phone-2`) is NOT doubled into `team-team-`.
	srv.ServeHTTP(httptest.NewRecorder(), authedWithToken("POST", "/v1/devices/self/telemetry", []byte(`{
		"device_id":"team-phone-2","display_name":"Aman Alt","platform":"android","mode":"remote_ready","capabilities":["gallery"],"telemetry":[]
	}`), "aman-tok"))
	srv.ServeHTTP(httptest.NewRecorder(), authedWithToken("POST", "/v1/devices/self/gallery", []byte(`{
		"device_id":"team-phone-2","total":1,"items":[{"index":0,"filename":"IMG_A.jpg","thumb_base64":"AAAA"}]
	}`), "aman-tok"))
	prefGal := httptest.NewRecorder()
	srv.ServeHTTP(prefGal, authedReq("GET", "/v1/devices/team-phone-2/gallery?offset=0&limit=30", nil))
	if prefGal.Code != http.StatusOK || !strings.Contains(prefGal.Body.String(), `"IMG_A.jpg"`) {
		t.Fatalf("expected canonical team-phone-2 gallery item, got %d %s", prefGal.Code, prefGal.Body.String())
	}

	// 4. Proactive FRIDAY message & self-initiated call to Aman.
	pro := httptest.NewRecorder()
	srv.ServeHTTP(pro, authedReq("POST", "/v1/proactive/trigger", []byte(`{
		"target_owner":"team:aman","thread_id":"thread-proactive","message":"Meeting in 10 mins","initiate_call":true,"call_reason":"Meeting Alert"
	}`)))
	if pro.Code != http.StatusCreated || !strings.Contains(pro.Body.String(), `"call_invite"`) {
		t.Fatalf("expected proactive call invite, got %d %s", pro.Code, pro.Body.String())
	}
	pendingCalls := httptest.NewRecorder()
	srv.ServeHTTP(pendingCalls, authedWithToken("GET", "/v1/calls/pending", nil, "aman-tok"))
	if pendingCalls.Code != http.StatusOK || !strings.Contains(pendingCalls.Body.String(), `"Meeting Alert"`) {
		t.Fatalf("expected aman pending proactive call, got %d %s", pendingCalls.Code, pendingCalls.Body.String())
	}
}
