package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ajay/friday/internal/calls"
	"github.com/ajay/friday/internal/httpapi"
	"github.com/ajay/friday/internal/memory"
	"github.com/ajay/friday/internal/models"
	"github.com/ajay/friday/internal/policy"
)

func TestHumanRelayCallsPerUserMemoryCogneeIsolationAndReminders(t *testing.T) {
	srv, clk, st := setupHTTPTest(t)

	// Start mock Cognee sidecar capturing strict per-dataset ingests & searches
	var cgMu sync.Mutex
	var ingested []map[string]any
	var searchReqs []map[string]any
	cogSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/cognee/ingest":
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) == nil {
				cgMu.Lock()
				ingested = append(ingested, body)
				cgMu.Unlock()
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/v1/cognee/search":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			cgMu.Lock()
			searchReqs = append(searchReqs, body)
			cgMu.Unlock()
			rawDS, _ := body["datasets"].([]any)
			var hits []string
			for _, d := range rawDS {
				if ds, _ := d.(string); ds == "user_team_devkumar" || ds == "friday_admin_all" {
					hits = append(hits, "[cognee] Dev Kumar rated FRIDAY app 9/10 and keeps bike key in TV drawer.")
					break
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": hits})
		default:
			http.NotFound(w, r)
		}
	}))
	defer cogSrv.Close()
	srv.SetCogneeClient(memory.NewCogneeClient(cogSrv.URL))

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

	ctx := context.Background()
	if err := st.EnsureOwner(ctx, "team:devkumar", "Dev Kumar"); err != nil {
		t.Fatalf("ensure dev: %v", err)
	}
	if err := st.EnsureOwner(ctx, "team:akshaypratap", "Akshay"); err != nil {
		t.Fatalf("ensure akshay: %v", err)
	}
	srv.SetAdminLoginConfig(httpapi.AdminLoginConfig{
		Owner:       "test-owner",
		DisplayName: "Ajay",
		Username:    "ajaypratap",
		Role:        "admin",
		AccessToken: "test-bearer-secret",
	})
	srv.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
		Owner:       "team:devkumar",
		DisplayName: "Dev Kumar",
		Username:    "devkumar",
		Role:        "teammate",
		AccessToken: "dev-tok",
	})
	srv.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
		Owner:       "team:akshaypratap",
		DisplayName: "Akshay",
		Username:    "akshaypratap",
		Role:        "teammate",
		AccessToken: "akshay-tok",
	})

	// 1. Admin asks Dev via call ("dev ko call karke pucho bike ki chabi kaha rakhi hai")
	relayRec := httptest.NewRecorder()
	srv.ServeHTTP(relayRec, authedReq("POST", "/v1/chat/dispatch", []byte(`{
		"thread_id":"th-admin-1","client_id":"ac-1","request_id":"ar-1",
		"prompt":"Dev ko call karke pucho bike ki chabi kaha rakhi hai"
	}`)))
	if relayRec.Code != http.StatusOK {
		t.Fatalf("relay dispatch failed: %d %s", relayRec.Code, relayRec.Body.String())
	}
	var relayResp struct {
		ActionType string                 `json:"action_type"`
		Relays     []httpapi.RelayMission `json:"relays"`
	}
	if err := json.Unmarshal(relayRec.Body.Bytes(), &relayResp); err != nil {
		t.Fatalf("unmarshal relay resp: %v", err)
	}
	if relayResp.ActionType != "relay_call" || len(relayResp.Relays) != 1 || relayResp.Relays[0].TargetOwner != "team:devkumar" {
		t.Fatalf("unexpected relay resp: %+v", relayResp)
	}
	devCallID := relayResp.Relays[0].CallID

	// Verify Dev sees pending incoming call with mission context, and Akshay does NOT.
	devPending := httptest.NewRecorder()
	srv.ServeHTTP(devPending, authedWithToken("GET", "/v1/calls/pending", nil, "dev-tok"))
	if devPending.Code != http.StatusOK || !strings.Contains(devPending.Body.String(), devCallID) || !strings.Contains(devPending.Body.String(), "bike ki chabi") {
		t.Fatalf("expected dev pending call with question context, got %d %s", devPending.Code, devPending.Body.String())
	}
	akshayPending := httptest.NewRecorder()
	srv.ServeHTTP(akshayPending, authedWithToken("GET", "/v1/calls/pending", nil, "akshay-tok"))
	if akshayPending.Code != http.StatusOK || strings.Contains(akshayPending.Body.String(), devCallID) {
		t.Fatalf("akshay should not receive dev's targeted call, got %d %s", akshayPending.Code, akshayPending.Body.String())
	}

	// Dev answers call & FRIDAY invokes submit_call_outcome
	if _, err := calls.NewService(st).AcceptCall(ctx, calls.AcceptCallInput{Owner: "team:devkumar", CallID: devCallID, DeviceID: "relay-phone"}); err != nil {
		t.Fatal(err)
	}
	mission := srv.ResolveRelayMissionForCall(ctx, devCallID, "team:devkumar")
	if mission == nil || mission.MissionID != relayResp.Relays[0].MissionID {
		t.Fatalf("expected active mission resolution on pickup, got %+v", mission)
	}
	devScopes := httpapi.DefaultScopesForRole("teammate")
	outRes := srv.ExecuteLiveToolCallForSession(ctx, "team:devkumar", "teammate", devCallID, mission, devScopes, "submit_call_outcome", map[string]any{
		"answer_summary":     "Bike ki chabi TV table ke drawer mein rakhi hai",
		"leave_message":      "Main shaam 6 baje tak office aunga",
		"callback_requested": false,
	})
	if okFlag, _ := outRes["ok"].(bool); !okFlag {
		t.Fatalf("submit_call_outcome failed: %+v", outRes)
	}

	// Verify Dev's exact reply & note were posted back to Admin's original thread!
	msgsRec := httptest.NewRecorder()
	srv.ServeHTTP(msgsRec, authedReq("GET", "/v1/snapshot", nil))
	if msgsRec.Code != http.StatusOK || !strings.Contains(msgsRec.Body.String(), "TV table ke drawer") || !strings.Contains(msgsRec.Body.String(), "6 baje tak office") {
		t.Fatalf("expected Dev's spoken reply in Admin thread, got %d %s", msgsRec.Code, msgsRec.Body.String())
	}

	// 2. Broadcast to ALL teammates ("teammates se pucho unhe app kaisa laga detail me rating lena")
	bcRec := httptest.NewRecorder()
	srv.ServeHTTP(bcRec, authedReq("POST", "/v1/chat/dispatch", []byte(`{
		"thread_id":"th-admin-1","client_id":"ac-2","request_id":"ar-2",
		"prompt":"Teammates se pucho unhe app kaisa laga detail me rating lena aur mujhe btao"
	}`)))
	if bcRec.Code != http.StatusOK {
		t.Fatalf("broadcast relay failed: %d %s", bcRec.Code, bcRec.Body.String())
	}
	var bcResp struct {
		ActionType string                 `json:"action_type"`
		Relays     []httpapi.RelayMission `json:"relays"`
	}
	_ = json.Unmarshal(bcRec.Body.Bytes(), &bcResp)
	if len(bcResp.Relays) != 2 {
		t.Fatalf("expected 2 relays for both teammates, got %d (%s)", len(bcResp.Relays), bcRec.Body.String())
	}

	// 3. Finalize Dev voice call transcript -> Verify SQLite transcript + Cognee dataset + Behavior profile + Admin cross-team recall vs Teammate strict isolation
	srv.FinalizeLiveCallSession("team:devkumar", "teammate", devCallID, nil, "Dev Kumar", "FRIDAY: Hi Dev, app kaisa laga?\nDev Kumar: App 9/10 hai, voice call bahut tez aur human jaisi lagti hai.", clk.NowUnixMS()-3000)

	// Wait briefly for async Cognee queue delivery
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		cgMu.Lock()
		n := len(ingested)
		cgMu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Verify strict Cognee dataset routing & mirror for Admin
	adminCtxItems := srv.BuildHumanContextForUser(ctx, "test-owner", "admin", "kal dev se kya baat hui thi?")
	var adminSawCognee, adminSawCall bool
	for _, ci := range adminCtxItems {
		if ci.Kind == "cognee_memory" && strings.Contains(ci.Text, "Dev Kumar") {
			adminSawCognee = true
		}
		if (ci.Kind == "past_call" || ci.Kind == "relay_answer") && strings.Contains(ci.Text, "Dev Kumar") {
			adminSawCall = true
		}
	}
	if !adminSawCognee || !adminSawCall {
		t.Fatalf("expected Admin context to include Dev's Cognee + Call records, got %+v", adminCtxItems)
	}

	// Verify Akshay (teammate) is strictly isolated from Dev's & Ajay's data
	akshayCtxItems := srv.BuildHumanContextForUser(ctx, "team:akshaypratap", "teammate", "dev ne kya rating di")
	for _, ci := range akshayCtxItems {
		if strings.Contains(ci.Text, "TV table") || strings.Contains(ci.Text, "Dev Kumar") || strings.Contains(ci.Text, "9/10") {
			t.Fatalf("STRICT ISOLATION BREACH: teammate Akshay received Dev/Admin data: %+v", ci)
		}
	}
	cgMu.Lock()
	var akshaySearchedDevDS bool
	for _, req := range searchReqs {
		if q, _ := req["query"].(string); strings.Contains(q, "dev ne kya rating di") {
			rawDS, _ := req["datasets"].([]any)
			for _, d := range rawDS {
				if ds, _ := d.(string); ds != "user_team_akshaypratap" {
					akshaySearchedDevDS = true
				}
			}
		}
	}
	cgMu.Unlock()
	if akshaySearchedDevDS {
		t.Fatalf("teammate Cognee search queried non-self dataset")
	}

	// Verify HTTP endpoints: Admin can view transcripts & behavior profiles; Teammate cannot view profiles
	txRec := httptest.NewRecorder()
	srv.ServeHTTP(txRec, authedReq("GET", "/v1/calls/transcripts", nil))
	if txRec.Code != http.StatusOK || !strings.Contains(txRec.Body.String(), "Dev Kumar") {
		t.Fatalf("expected admin call transcripts, got %d %s", txRec.Code, txRec.Body.String())
	}
	profAdmin := httptest.NewRecorder()
	srv.ServeHTTP(profAdmin, authedReq("GET", "/v1/profiles", nil))
	if profAdmin.Code != http.StatusOK || !strings.Contains(profAdmin.Body.String(), "team:devkumar") {
		t.Fatalf("expected admin user behavior profiles, got %d %s", profAdmin.Code, profAdmin.Body.String())
	}
	profTeam := httptest.NewRecorder()
	srv.ServeHTTP(profTeam, authedWithToken("GET", "/v1/profiles", nil, "akshay-tok"))
	if profTeam.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on /v1/profiles for teammate, got %d", profTeam.Code)
	}

	// 4. Teammate asks Ajay ("ajay se pucho yeh build kab deploy hoga") & completes cleanly, while laptop snooping stays blocked!
	tmRelayRec := httptest.NewRecorder()
	srv.ServeHTTP(tmRelayRec, authedWithToken("POST", "/v1/chat/dispatch", []byte(`{
		"thread_id":"th-akshay","client_id":"tk-1","request_id":"tr-1",
		"prompt":"Ajay se pucho yeh build kab deploy hoga"
	}`), "akshay-tok"))
	if tmRelayRec.Code != http.StatusOK {
		t.Fatalf("teammate relay failed: %d %s", tmRelayRec.Code, tmRelayRec.Body.String())
	}
	var tmRelayResp struct {
		ActionType string                 `json:"action_type"`
		Relays     []httpapi.RelayMission `json:"relays"`
	}
	_ = json.Unmarshal(tmRelayRec.Body.Bytes(), &tmRelayResp)
	if tmRelayResp.ActionType != "relay_call" || len(tmRelayResp.Relays) != 1 || tmRelayResp.Relays[0].TargetOwner != "test-owner" {
		t.Fatalf("expected relay targeting Ajay, got %+v", tmRelayResp)
	}
	_, err = srv.CompleteRelayMission(ctx, tmRelayResp.Relays[0].MissionID, "Aaj shaam 7 baje deploy karenge", "", "", false)
	if err != nil {
		t.Fatalf("complete ajay relay: %v", err)
	}
	akMsgs := httptest.NewRecorder()
	srv.ServeHTTP(akMsgs, authedWithToken("GET", "/v1/snapshot", nil, "akshay-tok"))
	if akMsgs.Code != http.StatusOK || !strings.Contains(akMsgs.Body.String(), "7 baje deploy") {
		t.Fatalf("expected Ajay's reply in Akshay chat, got %d %s", akMsgs.Code, akMsgs.Body.String())
	}

	// Restricted host prompt remains blocked for teammates
	tmBlocked := httptest.NewRecorder()
	srv.ServeHTTP(tmBlocked, authedWithToken("POST", "/v1/chat/dispatch", []byte(`{
		"thread_id":"th-akshay","client_id":"tk-2","request_id":"tr-2",
		"prompt":"Show connected devices on Ajay's laptop"
	}`), "akshay-tok"))
	if tmBlocked.Code != http.StatusOK || !strings.Contains(tmBlocked.Body.String(), `"action_type":"restricted"`) {
		t.Fatalf("expected restricted response for laptop access by teammate, got %d %s", tmBlocked.Code, tmBlocked.Body.String())
	}

	// 5. Early hangup on active relay mission (empty transcript) MUST STILL notify Admin cleanly instead of silently sticking in_call!
	if _, err := calls.NewService(st).AcceptCall(ctx, calls.AcceptCallInput{Owner: bcResp.Relays[0].TargetOwner, CallID: bcResp.Relays[0].CallID, DeviceID: "relay-phone"}); err != nil {
		t.Fatal(err)
	}
	mEmpty := srv.ResolveRelayMissionForCall(ctx, bcResp.Relays[0].CallID, bcResp.Relays[0].TargetOwner)
	if mEmpty == nil {
		t.Fatalf("expected unresolved broadcast mission for early-hangup test")
	}
	srv.FinalizeLiveCallSession(bcResp.Relays[0].TargetOwner, "teammate", bcResp.Relays[0].CallID, mEmpty, bcResp.Relays[0].TargetName, "", clk.NowUnixMS()-1000)
	earlySnap := httptest.NewRecorder()
	srv.ServeHTTP(earlySnap, authedReq("GET", "/v1/snapshot", nil))
	if !strings.Contains(earlySnap.Body.String(), "disconnect ho gayi") {
		t.Fatalf("expected honest early-disconnect relay notice in Admin chat, got %s", earlySnap.Body.String())
	}

	// 7. Teammate browser takeover works ONLY on own teammate browser task; Admin tasks stay forbidden!
	tmBrowser := httptest.NewRecorder()
	srv.ServeHTTP(tmBrowser, authedWithToken("POST", "/v1/chat/dispatch", []byte(`{
		"thread_id":"th-akshay","client_id":"tk-b1","request_id":"tr-b1",
		"prompt":"Open https://example.com in browser"
	}`), "akshay-tok"))
	var tmBResp struct {
		TaskID        string `json:"task_id"`
		BrowserActive bool   `json:"browser_active"`
	}
	_ = json.Unmarshal(tmBrowser.Body.Bytes(), &tmBResp)
	if tmBrowser.Code != http.StatusOK || !tmBResp.BrowserActive || tmBResp.TaskID == "" {
		t.Fatalf("expected teammate browser launch, got %d %s", tmBrowser.Code, tmBrowser.Body.String())
	}
	tmTake := httptest.NewRecorder()
	srv.ServeHTTP(tmTake, authedWithToken("POST", "/v1/tasks/"+tmBResp.TaskID+"/takeover/pause", []byte(`{"origin_url":"https://example.com"}`), "akshay-tok"))
	if tmTake.Code != http.StatusOK || !strings.Contains(tmTake.Body.String(), `"takeover_paused"`) {
		t.Fatalf("expected teammate takeover pause on OWN browser task, got %d %s", tmTake.Code, tmTake.Body.String())
	}
	admBrowser := httptest.NewRecorder()
	srv.ServeHTTP(admBrowser, authedReq("POST", "/v1/chat/dispatch", []byte(`{
		"thread_id":"th-admin-1","client_id":"ac-b1","request_id":"ar-b1",
		"prompt":"Open https://example.com in cloud browser"
	}`)))
	var admBResp struct {
		TaskID string `json:"task_id"`
	}
	_ = json.Unmarshal(admBrowser.Body.Bytes(), &admBResp)
	crossTake := httptest.NewRecorder()
	srv.ServeHTTP(crossTake, authedWithToken("POST", "/v1/tasks/"+admBResp.TaskID+"/takeover/pause", []byte(`{}`), "akshay-tok"))
	if crossTake.Code == http.StatusOK {
		t.Fatalf("SECURITY BREACH: teammate took over Admin browser task: %s", crossTake.Body.String())
	}

	// 8. Wipe all chats (DELETE /v1/chats/wipe) erases chats/transcripts/relays while preserving accounts & login!
	wipeTeam := httptest.NewRecorder()
	srv.ServeHTTP(wipeTeam, authedWithToken("DELETE", "/v1/chats/wipe", nil, "akshay-tok"))
	if wipeTeam.Code != http.StatusForbidden {
		t.Fatalf("expected 403 wipe for teammate, got %d", wipeTeam.Code)
	}
	wipeAdmin := httptest.NewRecorder()
	srv.ServeHTTP(wipeAdmin, authedReq("DELETE", "/v1/chats/wipe", nil))
	if wipeAdmin.Code != http.StatusOK || !strings.Contains(wipeAdmin.Body.String(), `"wiped":true`) {
		t.Fatalf("expected 200 admin chat wipe, got %d %s", wipeAdmin.Code, wipeAdmin.Body.String())
	}
	postWipeSnap := httptest.NewRecorder()
	srv.ServeHTTP(postWipeSnap, authedReq("GET", "/v1/snapshot", nil))
	if strings.Contains(postWipeSnap.Body.String(), "TV table") || strings.Contains(postWipeSnap.Body.String(), "Client demo") {
		t.Fatalf("expected wiped snapshot after DELETE /v1/chats/wipe, got %s", postWipeSnap.Body.String())
	}
	// Accounts must remain usable after wipe!
	postWipeRelay := httptest.NewRecorder()
	srv.ServeHTTP(postWipeRelay, authedReq("GET", "/v1/relays", nil))
	if postWipeRelay.Code != http.StatusOK || !strings.Contains(postWipeRelay.Body.String(), `[]`) {
		t.Fatalf("expected empty relays & valid auth after wipe, got %d %s", postWipeRelay.Code, postWipeRelay.Body.String())
	}

	// 6. Voice reminder scheduling ("kal 10:00") -> advances clock -> ProactiveDaemonTick fires real incoming call!
	adminScopes := httpapi.DefaultScopesForRole("admin")
	remOut := srv.ExecuteLiveToolCallForSession(ctx, "test-owner", "admin", "", nil, adminScopes, "schedule_call_reminder", map[string]any{
		"when_phrase": "kal 10:00",
		"topic":       "Client demo meeting",
	})
	if okFlag, _ := remOut["ok"].(bool); !okFlag {
		t.Fatalf("schedule_call_reminder failed: %+v", remOut)
	}
	nextFire, _ := remOut["next_fire_utc"].(int64)
	if nextFire <= clk.NowUnixMS() {
		t.Fatalf("expected future reminder timestamp, got %d (now=%d)", nextFire, clk.NowUnixMS())
	}
	clk.SetUnixMS(nextFire + 120_000)
	srv.ProactiveDaemonTick(ctx)

	adminPending := httptest.NewRecorder()
	srv.ServeHTTP(adminPending, authedReq("GET", "/v1/calls/pending", nil))
	if adminPending.Code != http.StatusOK || !strings.Contains(adminPending.Body.String(), "Client demo meeting") {
		t.Fatalf("expected proactive incoming call when reminder matured, got %d %s", adminPending.Code, adminPending.Body.String())
	}

}
