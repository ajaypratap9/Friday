package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/ajay/friday/internal/devices"
)

// A read-only projection. Do not serialize the call record, question, device key,
// command payload, or task request to a dashboard.
func (s *Server) handleDeskOverview(w http.ResponseWriter, r *http.Request, owner, _ string) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "private, no-store")
	fail := func() { writeErr(w, 503, "OVERVIEW", "Overview unavailable") }
	list, err := s.devices.ListWorkspaceDevices(ctx, owner)
	if err != nil {
		fail()
		return
	}
	if list == nil {
		list = []devices.DeviceView{}
	}
	now := s.store.Clock().NowUnixMS()
	fixes := map[string]json.RawMessage{}
	rows, err := s.store.Reader().QueryContext(ctx, `SELECT t.device_id,t.payload_json FROM device_telemetry t
 JOIN devices d ON d.owner=t.owner AND d.device=t.device_id
 WHERE (t.owner=? OR t.owner LIKE 'team:%') AND d.revoked_utc IS NULL AND d.mode<>'revoked'
 AND t.category='location' AND t.granted=1 AND t.updated_utc>?`, owner, now-60000)
	if err != nil {
		fail()
		return
	}
	for rows.Next() {
		var id string
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			rows.Close()
			fail()
			return
		}
		if devices.ActiveFix(data, now) {
			var fix struct {
				Lat       float64 `json:"lat"`
				Lon       float64 `json:"lon"`
				Accuracy  float64 `json:"accuracy_m"`
				Timestamp int64   `json:"timestamp"`
				Until     int64   `json:"expires_utc"`
			}
			if json.Unmarshal(data, &fix) == nil {
				fixes[id], _ = json.Marshal(fix)
			}
		}
	}
	rows.Close()
	if rows.Err() != nil {
		fail()
		return
	}
	jobs := map[string]int{}
	rows, err = s.store.Reader().QueryContext(ctx, "SELECT state,count(*) FROM tasks WHERE owner=? AND state NOT IN ('succeeded','cancelled','failed','expired') GROUP BY state", owner)
	if err != nil {
		fail()
		return
	}
	for rows.Next() {
		var state string
		var n int
		if err := rows.Scan(&state, &n); err != nil {
			rows.Close()
			fail()
			return
		}
		jobs[state] = n
	}
	rows.Close()
	if rows.Err() != nil {
		fail()
		return
	}
	type status struct {
		ID       string `json:"id"`
		State    string `json:"state"`
		Accepted int    `json:"accepted"`
		Ringing  int    `json:"ringing"`
		Failed   int    `json:"failed"`
	}
	history := []status{}
	rows, err = s.store.Reader().QueryContext(ctx, `SELECT c.call_id,c.state,
 count(CASE WHEN d.state='accepted' THEN 1 END),count(CASE WHEN d.state='ringing' THEN 1 END),count(CASE WHEN d.state='failed' THEN 1 END)
 FROM calls c LEFT JOIN call_delivery d USING(owner,call_id)
 WHERE c.owner=? OR EXISTS(SELECT 1 FROM relay_missions m WHERE m.call_id=c.call_id AND m.target_owner=c.owner AND m.requester_owner=?)
 GROUP BY c.owner,c.call_id ORDER BY c.expires DESC LIMIT 8`, owner, owner)
	if err != nil {
		fail()
		return
	}
	defer rows.Close()
	for rows.Next() {
		var x status
		if err := rows.Scan(&x.ID, &x.State, &x.Accepted, &x.Ringing, &x.Failed); err != nil {
			fail()
			return
		}
		history = append(history, x)
	}
	if rows.Err() != nil {
		fail()
		return
	}
	writeJSON(w, 200, map[string]any{"devices": list, "jobs": jobs, "approvals": jobs["waiting_approval"], "calls": history, "locations": fixes, "now": now})
}

// Only return the recent personal desk thread, never the whole account snapshot.
func (s *Server) handleDeskHistory(w http.ResponseWriter, r *http.Request, owner, _ string) {
	w.Header().Set("Cache-Control", "private, no-store")
	rows, err := s.chatSvc.ListThreadMessages(r.Context(), owner, "thread-desk", 40)
	if err != nil {
		writeErr(w, 503, "DESK_HISTORY", "Desk history unavailable")
		return
	}
	type turn struct {
		AI   bool   `json:"ai"`
		Text string `json:"text"`
	}
	out := make([]turn, 0, len(rows))
	for _, row := range rows {
		out = append(out, turn{AI: strings.HasPrefix(row.SenderDevice, "friday-ai"), Text: row.Body})
	}
	writeJSON(w, 200, map[string]any{"messages": out})
}
