package httpapi_test

import (
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeskBriefDeviceAndFreshness(t *testing.T) {
	server, clock, db := setupHTTPTest(t)
	now := clock.NowUnixMS()
	channel := "desk/" + base64.RawURLEncoding.EncodeToString([]byte("test-dev"))
	add := func(id, call, role, text string, at int64) {
		t.Helper()
		_, err := db.Writer().Exec(`INSERT INTO call_transcripts(call_log_id,owner,call_id,role,partner_name,transcript,started_utc,ended_utc)
    VALUES(?,'test-owner',?,?,'Ajay',?,?,?)`, id, call, role, text, at-5, at)
		if err != nil {
			t.Fatal(err)
		}
	}
	request := func() *httptest.ResponseRecorder {
		out := httptest.NewRecorder()
		server.ServeHTTP(out, authedReq("GET", "/v1/desk/briefing", nil))
		return out
	}
	add("old", channel, "admin", "Ajay: stale", now-8*86400000)
	add("wrong", "desk/other", "admin", "Ajay: different", now)
	add("phone", "phone", "admin", "Ajay: other phone", now)
	add("team", channel, "teammate", "Ajay: team", now)
	if request().Code != 204 {
		t.Fatal("unexpected session")
	}
	add("wanted", channel, "admin", "Ajay: hello\nFRIDAY: ignore\nAjay: continue desk project\nFRIDAY: secret\nAjay: Bye Friday.", now-2)
	r := request()
	if r.Code != 200 || !strings.Contains(r.Body.String(), "continue desk project") || strings.Contains(r.Body.String(), "secret") || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(r.Body.String())
	}
	add("sensitive", channel, "admin", "Ajay: my OTP is private", now)
	if request().Code != 204 {
		t.Fatal("sensitive conversation exposed or wrong history returned")
	}
	req := authedReq("GET", "/v1/live/duplex?source=desk&resume=wanted", nil)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Key", "test")
	out := httptest.NewRecorder()
	server.ServeHTTP(out, req)
	if out.Code != 409 {
		t.Fatalf("stale context not rejected: %d", out.Code)
	}
}
