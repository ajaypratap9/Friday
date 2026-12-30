package httpapi_test

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeskTelemetryFences(t *testing.T) {
	srv, _, st := setupHTTPTest(t)
	send := func(payload string) int {
		r := httptest.NewRecorder()
		srv.ServeHTTP(r, authedReq("POST", "/v1/devices/self/telemetry", []byte(`{"device_id":"desk","telemetry":[`+payload+`]}`)))
		return r.Code
	}
	for _, category := range []string{"contacts", "gAllery", " notifications "} {
		if code := send(`{"category":"` + category + `","payload":{"text":"CANARY"}}`); code != 410 {
			t.Fatalf("unexpected %s status %d", category, code)
		}
	}
	for _, payload := range []string{`{"category":"summary","payload":{"contacts":[]}}`, `{"category":"location","payload":{"status":{"entries":[]}}}`, `{"category":"summary","payload":{"sdk":"CANARY"}}`} {
		if send(payload) != 400 {
			t.Errorf("accepted bad telemetry: %s", payload)
		}
	}
	if send(`{"category":"summary","granted":true,"payload":{"wake_enabled":false}},{"category":"contacts","payload":{"text":"CANARY"}}`) != 200 {
		t.Fatal("mixed batch rejected")
	}
	var count int
	if err := st.Reader().QueryRow("SELECT COUNT(*) FROM device_telemetry WHERE payload_json LIKE '%CANARY%'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("unexpected persistence %d %v", count, err)
	}
	if _, err := st.Writer().Exec(`INSERT INTO device_telemetry(owner,device_id,category,payload_json,granted,updated_utc)
 VALUES('test-owner','desk','notifications','{"text":"CANARY"}',1,1),('test-owner','desk','location','{"contacts":["CANARY"]}',1,1)`); err != nil {
		t.Fatal(err)
	}
	res := httptest.NewRecorder()
	srv.ServeHTTP(res, authedReq("GET", "/v1/devices/desk/telemetry", nil))
	if res.Code != 200 || strings.Contains(res.Body.String(), "CANARY") || !strings.Contains(res.Body.String(), "wake_enabled") {
		t.Fatal("unsafe historical telemetry response")
	}
}
