package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/ajay/friday/internal/tasks"
	"github.com/google/uuid"
)

// Only task identities cross this boundary. Window titles, screen contents
// and camera frames never become personal facts.
type deskSelection struct {
	Token    string `json:"token"`
	Window   string `json:"window"`
	Display  string `json:"display_revision"`
	Width    int    `json:"width,omitempty"`
	Selected string `json:"selected"`
	Left     string `json:"left,omitempty"`
	Previous string `json:"previous,omitempty"`
}

var refPrompt = regexp.MustCompile(`(?i)\b(ye|yeh|iska|isko|ise|left wala|pehle wala|pahle wala)\b.*\b(dikha\w*|khol\w*|version|click|select|continue|resume|open)\b`)
var refID = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,96}$`)

func scopeDefaults(thread, project string) (string, string) {
	if thread == "" {
		thread = "thread-default"
	}
	if project == "" {
		project = "vision-agent"
	}
	return thread, project
}
func (s *Server) getSelection(ctx context.Context, owner, device, thread, project, name string) deskSelection {
	thread, project = scopeDefaults(thread, project)
	var raw string
	var result deskSelection
	err := s.store.Reader().QueryRowContext(ctx, `SELECT snapshot FROM desk_references WHERE owner=? AND thread=? AND project=? AND device=? AND name=? AND expires>?`, owner, thread, project, device, name, s.store.Clock().NowUnixMS()).Scan(&raw)
	if err == nil {
		_ = json.Unmarshal([]byte(raw), &result)
	}
	return result
}
func (s *Server) handleDeskReference(w http.ResponseWriter, r *http.Request, owner, device string) {
	var in struct {
		deskSelection
		Thread  string `json:"thread_id"`
		Project string `json:"project"`
		Name    string `json:"name"`
		Op      string `json:"op"`
	}
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	thread, project := scopeDefaults(in.Thread, in.Project)
	now := s.store.Clock().NowUnixMS()
	if device == "" || in.Name != "" && !refID.MatchString(in.Name) {
		writeErr(w, 400, "INVALID_REFERENCE", "Use a short workspace name")
		return
	}
	selection := in.deskSelection
	expires := now + 30000
	switch in.Op {
	case "select":
		if in.Name != "" || !refID.MatchString(in.Window) || !refID.MatchString(in.Display) || in.Selected == "" {
			writeErr(w, 400, "INVALID_SELECTION", "Supply window, display revision and selected task")
			return
		}
		for _, id := range []string{in.Selected, in.Left, in.Previous} {
			if id == "" {
				continue
			}
			var ok bool
			if e := s.store.Reader().QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM live_runs JOIN tasks USING(owner,task) WHERE owner=? AND task=? AND project=? AND thread=? AND private=0)`, owner, id, project, thread).Scan(&ok); e != nil || !ok {
				writeErr(w, 409, "STALE_SELECTION", "Select the current task again")
				return
			}
		}
		selection.Token = uuid.NewString()
	case "save":
		selection = s.getSelection(ctx, owner, device, thread, project, "")
		if in.Name == "" || selection.Token == "" || selection.Token != in.Token {
			writeErr(w, 409, "STALE_SELECTION", "Select the current task again")
			return
		}
		expires = now + 86400000
	case "get":
		selection = s.getSelection(ctx, owner, device, thread, project, in.Name)
		if selection.Token == "" {
			w.WriteHeader(204)
			return
		}
		// A saved workspace is a list of IDs. Re-opening requires a fresh selection.
		if in.Name != "" {
			selection.Token = ""
		}
		writeJSON(w, 200, selection)
		return
	case "forget":
		if _, err := s.store.Writer().ExecContext(ctx, "DELETE FROM desk_references WHERE owner=? AND device=? AND thread=? AND project=? AND name=? AND (?='' OR json_extract(snapshot,'$.token')=?)", owner, device, thread, project, in.Name, in.Token, in.Token); err != nil {
			writeErr(w, 500, "DB_ERROR", "Could not clear selection")
			return
		}
		w.WriteHeader(204)
		return
	default:
		writeErr(w, 400, "INVALID_OP", "Unknown selection operation")
		return
	}
	raw, _ := json.Marshal(selection)
	_, err := s.store.Writer().ExecContext(ctx, `INSERT INTO desk_references(owner,thread,project,device,name,snapshot,expires) VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(owner,thread,project,device,name) DO UPDATE SET snapshot=excluded.snapshot,expires=excluded.expires`, owner, thread, project, device, in.Name, string(raw), expires)
	if err != nil {
		writeErr(w, 500, "DB_ERROR", "Could not save workspace")
		return
	}
	writeJSON(w, 200, selection)
}

func (s *Server) referenceReply(ctx context.Context, owner string, turn voiceTurn) (string, string) {
	const clarify = "Kaunsa result? Current screen par dobara select karo."
	ref := s.getSelection(ctx, owner, turn.Device, turn.Thread, turn.Project, "")
	if ref.Token == "" || turn.Snapshot != ref.Token {
		return "", clarify
	}
	lower := strings.ToLower(turn.Text)
	id := ref.Selected
	if strings.Contains(lower, "left wala") {
		id = ref.Left
	} else if containsAny(lower, "pehle wala", "pahle wala") {
		id = ref.Previous
	}
	if id == "" {
		return "", clarify
	}
	var raw string
	err := s.store.Reader().QueryRowContext(ctx, `SELECT progress_json FROM live_runs WHERE owner=? AND task=? AND private=0`, owner, id).Scan(&raw)
	var p tasks.Progress
	if err != nil || json.Unmarshal([]byte(raw), &p) != nil {
		return "", clarify
	}
	second := containsAny(lower, "second version", "2nd version", "dusra version")
	// An action number is not a revision. Group verified samples by viewport.
	type measurement struct {
		WidthPx, ScrollWidth, OverflowPx int
		Artifact                         string
	}
	versions := map[int][]measurement{}
	var latest measurement
	for _, row := range p.History {
		_, payload, ok := strings.Cut(row, ". viewport ")
		if !ok {
			continue
		}
		var sample measurement
		if json.Unmarshal([]byte(payload), &sample) != nil || sample.WidthPx == 0 || ref.Width != 0 && ref.Width != sample.WidthPx {
			continue
		}
		versions[sample.WidthPx] = append(versions[sample.WidthPx], sample)
		latest = sample
	}
	if second {
		found := 0
		for _, list := range versions {
			if len(list) > 1 {
				found++
				latest = list[1]
			}
		}
		if found == 0 {
			return id, "Second version abhi available nahi hai."
		}
		if found > 1 {
			return "", "Kis width ka second version dikhaun?"
		}
	}
	if latest.WidthPx != 0 {
		text := fmt.Sprintf("%dpx · document %dpx · overflow %dpx", latest.WidthPx, latest.ScrollWidth, latest.OverflowPx)
		if latest.Artifact != "" && refID.MatchString(latest.Artifact) {
			text += " · /v1/artifacts/" + latest.Artifact + "/content"
		}
		return id, text
	}
	if ref.Width != 0 {
		return "", clarify
	}
	if len(p.History) > 0 {
		return id, p.History[len(p.History)-1]
	}
	return id, "Task " + id + " · Abhi koi saved result nahi hai."
}

// Desk tasks are limited to the signed-in owner. Do not return the original
// prompt or credentials to a panel listing.
func (s *Server) handleDeskTasks(w http.ResponseWriter, r *http.Request, owner, device string) {
	rows, err := s.store.Reader().QueryContext(r.Context(), `SELECT t.task,t.project,l.thread,t.state,t.reason,s.generation,l.progress_json,s.receipt
 FROM live_runs l JOIN tasks t USING(owner,task) JOIN steps s USING(owner,task)
 WHERE l.owner=? AND l.private=0 AND t.expires>? ORDER BY t.updated_utc DESC LIMIT 20`, owner, s.store.Clock().NowUnixMS())
	if err != nil {
		writeErr(w, 500, "TASKS_UNAVAILABLE", "Could not list tasks")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, project, thread, state, reason, raw string
		var gen int64
		var receipt *string
		var progress tasks.Progress
		if rows.Scan(&id, &project, &thread, &state, &reason, &gen, &raw, &receipt) != nil || json.Unmarshal([]byte(raw), &progress) != nil {
			writeErr(w, 500, "TASKS_UNAVAILABLE", "Could not read task")
			return
		}
		out = append(out, map[string]any{"task_id": id, "project": project, "thread_id": thread, "state": state, "reason": reason, "generation": gen, "cursor": progress.Cursor, "history": progress.History, "receipt": receipt, "pending": progress.Pending})
	}
	if rows.Err() != nil {
		writeErr(w, 500, "TASKS_UNAVAILABLE", "Refresh tasks")
		return
	}
	writeJSON(w, 200, map[string]any{"tasks": out})
}

func (s *Server) captureDeskTurn(ctx context.Context, owner string, turn voiceTurn) voiceTurn {
	// Only a single fresh, explicitly selected panel result can supply scope.
	rows, e := s.store.Reader().QueryContext(ctx, `SELECT thread,project,snapshot FROM desk_references
 WHERE owner=? AND device=? AND name='' AND expires>? AND json_extract(snapshot,'$.window')='desk-panel' LIMIT 2`, owner, turn.Device, s.store.Clock().NowUnixMS())
	if e != nil {
		return turn
	}
	defer rows.Close()
	var thread, project, raw string
	var ref deskSelection
	if !rows.Next() || rows.Scan(&thread, &project, &raw) != nil || rows.Next() || rows.Err() != nil || json.Unmarshal([]byte(raw), &ref) != nil {
		return turn
	}
	turn.Project, turn.Thread, turn.Snapshot = project, thread, ref.Token
	return turn
}
