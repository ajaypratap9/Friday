package httpapi_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ajay/friday/internal/calls"
)

type capturePush struct {
	n       atomic.Int32
	failure error
}

func (c *capturePush) Send(_ context.Context, _ calls.Push) error { c.n.Add(1); return c.failure }

func TestCompanionDeliveryAndMissedQuestion(t *testing.T) {
	ctx := context.Background()
	srv, clk, st := setupHTTPTest(t)
	owner := "test-owner"
	if err := st.EnsureOwner(ctx, "friend", "Friend"); err != nil {
		t.Fatal(err)
	}
	svc := calls.NewService(st)
	push := &capturePush{}
	req := func(method, path, body string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, authedReq(method, "/v1/calls/"+path, []byte(body)))
		if rec.Code != want {
			t.Fatalf("%s %d %s", path, rec.Code, rec.Body.String())
		}
	}
	tick := func() {
		t.Helper()
		if err := srv.CompanionTick(ctx, push); err != nil {
			t.Fatal(err)
		}
	}
	check := func(query, want string) {
		t.Helper()
		var got string
		if err := st.Reader().QueryRow(query).Scan(&got); err != nil || got != want {
			t.Fatalf("%s %s want %s err %v", query, got, want, err)
		}
	}
	invite := func() string {
		t.Helper()
		inv, err := svc.CreateInvite(ctx, calls.CreateInviteInput{Owner: owner, Reason: "Question"})
		if err != nil {
			t.Fatal(err)
		}
		_, err = st.Writer().Exec("INSERT INTO relay_missions(mission_id,requester_owner,requester_name,target_owner,target_name,question_text,call_id,created_utc,updated_utc) VALUES(?,'friend','Friend',?,'Me','How was the demo?',?,?,?)", inv.CallID, owner, inv.CallID, clk.NowUnixMS(), clk.NowUnixMS())
		if err != nil {
			t.Fatal(err)
		}
		return inv.CallID
	}
	req("PUT", "endpoint", `{"installation":"one","provider":"fcm","token":"bad"}`, 400)
	req("PUT", "endpoint", `{"installation":"one","provider":"fcm","token":"`+strings.Repeat("x", 64)+`"}`, 204)
	id := invite()
	tick()
	tick()
	if push.n.Load() != 1 {
		t.Fatalf("dispatch count %d", push.n.Load())
	}
	check("SELECT state FROM call_delivery", "accepted")
	check("SELECT state FROM relay_missions", "pending")
	if srv.ResolveRelayMissionForCall(ctx, id, owner) != nil {
		t.Fatal("unclaimed mission")
	}
	req("POST", id+"/ringing", `{"installation":"one"}`, 204)
	check("SELECT state FROM relay_missions", "ringing")
	done := make(chan error, 2)
	for _, d := range []string{"one", "two"} {
		go func(dev string) {
			_, e := svc.AcceptCall(ctx, calls.AcceptCallInput{Owner: owner, CallID: id, DeviceID: dev})
			done <- e
		}(d)
	}
	a, b := <-done, <-done
	if a != nil && b != nil || a == nil && b == nil || !errors.Is(errors.Join(a, b), calls.ErrAlreadyClaimed) {
		t.Fatalf("race %v %v", a, b)
	}
	check("SELECT state FROM relay_missions", "in_call")
	r := authedReq("GET", "/v1/live/duplex?call_id="+id, nil)
	r.Header.Set("Upgrade", "websocket")
	r.Header.Set("Connection", "Upgrade")
	r.Header.Set("Sec-WebSocket-Key", "test")
	missing := httptest.NewRecorder()
	srv.ServeHTTP(missing, r)
	if missing.Code != 409 {
		t.Fatalf("missing media ticket %d", missing.Code)
	}
	history := httptest.NewRecorder()
	srv.ServeHTTP(history, authedReq("GET", "/v1/calls", nil))
	if history.Code != 200 || strings.Contains(history.Body.String(), "mtk-") {
		t.Fatal("call history must omit media tickets")
	}

	if _, err := svc.DeclineOrExpire(ctx, owner, id, "late"); !errors.Is(err, calls.ErrAlreadyClaimed) {
		t.Fatal(err)
	}
	req("POST", id+"/ringing", `{"installation":"one"}`, 409)
	id = invite()
	push.failure = calls.ErrUnregistered
	tick()
	check("SELECT count(*) FROM call_endpoints", "0")
	clk.AdvanceMS(40_000)
	tick()
	tick()
	req("POST", id+"/ringing", `{"installation":"one"}`, 409)
	check("SELECT count(*) FROM missed_questions WHERE posted=1", "1")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, authedReq("GET", "/v1/snapshot", nil))
	if !strings.Contains(rec.Body.String(), "How was the demo?") {
		t.Fatalf("missing question, status %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, authedReq("GET", "/v1/desk/overview", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), id) || strings.Contains(rec.Body.String(), "How was") || strings.Contains(rec.Body.String(), "mtk-") {
		t.Fatal("unsafe call overview", rec.Code)
	}
}

func TestLocationStopExpiryAndRevocation(t *testing.T) {
	srv, clk, st := setupHTTPTest(t)
	send := func(grant string) int {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, authedReq("POST", "/v1/devices/self/telemetry", []byte(`{"device_id":"my-phone","telemetry":[{"category":"location","granted":`+grant+`,"payload":{"lat":28.1234,"lon":77.111,"timestamp":1766590000000,"accuracy_m":24,"expires_utc":1766590040000}}]}`)))
		return rec.Code
	}
	visible := func(want bool) {
		t.Helper()
		for _, path := range []string{"/v1/desk/overview", "/v1/devices/my-phone/telemetry"} {
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, authedReq("GET", path, nil))
			if rec.Code != 200 || strings.Contains(rec.Body.String(), "28.1234") != want {
				t.Fatalf("unsafe share %s %d %v", path, rec.Code, want)
			}
		}
	}
	if send("true") != 200 {
		t.Fatal("push")
	}
	visible(true)
	send("false")
	visible(false)
	send("true")
	visible(true)
	clk.AdvanceMS(40000)
	visible(false)
	if _, err := st.Writer().Exec("UPDATE devices SET mode='revoked' WHERE device='my-phone'"); err != nil {
		t.Fatal(err)
	}
	if send("true") == 200 {
		t.Fatal("revoked heartbeat")
	}
}
