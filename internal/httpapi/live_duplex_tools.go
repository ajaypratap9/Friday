package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/memory"
	"github.com/ajay/friday/internal/policy"
	"github.com/ajay/friday/internal/tasks"
)

func buildLiveToolDeclarations(scopes UserScopes, isAdmin, hasActiveMission bool) []map[string]any {
	var decls []map[string]any

	if isAdmin && scopes.CanDesktopControl {
		decls = append(decls, map[string]any{
			"name":        "run_desktop_task",
			"description": "Control Ajay's Linux Laptop desktop visually using mouse cursor and keyboard (open Brave, YouTube, Files, VS Code, Terminal, click buttons, type text, scroll, or play media).",
			"parameters": map[string]any{
				"type": "OBJECT",
				"properties": map[string]any{
					"goal": map[string]any{"type": "STRING", "description": "Clear imperative desktop goal for the visual agent."},
					"url":  map[string]any{"type": "STRING", "description": "Optional direct https:// URL to open if relevant."},
				},
				"required": []string{"goal"},
			},
		})
	}

	if scopes.CanBrowserTask {
		decls = append(decls, map[string]any{
			"name":        "run_browser_task",
			"description": "Open and operate FRIDAY Cloud Browser visually with cursor and keyboard to search, inspect websites, or perform web tasks.",
			"parameters": map[string]any{
				"type": "OBJECT",
				"properties": map[string]any{
					"goal": map[string]any{"type": "STRING", "description": "What to accomplish in the cloud browser."},
					"url":  map[string]any{"type": "STRING", "description": "Optional starting https:// URL."},
				},
				"required": []string{"goal"},
			},
		})
	}

	if isAdmin && scopes.CanDevices {
		decls = append(decls,
			map[string]any{
				"name":        "list_connected_devices",
				"description": "List all paired devices (Ajay's Laptop, Ajay's OnePlus Admin phone, and Teammate phones) with IDs and online status.",
				"parameters":  map[string]any{"type": "OBJECT", "properties": map[string]any{}},
			},
			map[string]any{
				"name":        "get_device_data",
				"description": "Read real notifications, contacts, location, battery/network, or recent photo filenames from a connected phone or laptop.",
				"parameters": map[string]any{
					"type": "OBJECT",
					"properties": map[string]any{
						"device_id": map[string]any{"type": "STRING", "description": "Device ID or keyword like 'oneplus', 'admin', 'teammate', or 'laptop'."},
						"category":  map[string]any{"type": "STRING", "description": "One of: notifications, contacts, location, battery_network, gallery, or all."},
					},
					"required": []string{"device_id"},
				},
			},
			map[string]any{
				"name":        "send_device_command",
				"description": "Send a live utility command to a paired phone (refresh_telemetry, location_ping, sync_gallery, or ring_alert).",
				"parameters": map[string]any{
					"type": "OBJECT",
					"properties": map[string]any{
						"device_id": map[string]any{"type": "STRING", "description": "Target device ID or keyword like 'oneplus' or 'teammate'."},
						"command":   map[string]any{"type": "STRING", "description": "One of: refresh_telemetry, location_ping, sync_gallery, ring_alert."},
					},
					"required": []string{"device_id", "command"},
				},
			},
		)
	}

	if scopes.CanMemory || scopes.CanCall {
		decls = append(decls, map[string]any{
			"name":        "schedule_call_reminder",
			"description": "Schedule a reminder at a requested date/time or relative time (e.g. 'kal 10:00', 'tomorrow 9am', 'today 18:30') so FRIDAY remembers and rings this user's phone right at that time.",
			"parameters": map[string]any{
				"type": "OBJECT",
				"properties": map[string]any{
					"when_phrase": map[string]any{"type": "STRING", "description": "Natural date/time phrase like 'kal 10:00', 'tomorrow 09:30', or 'today 19:00'."},
					"topic":       map[string]any{"type": "STRING", "description": "What FRIDAY should remind them about (e.g. meeting topic)."},
				},
				"required": []string{"when_phrase", "topic"},
			},
		})
	}

	if hasActiveMission {
		decls = append(decls, map[string]any{
			"name":        "submit_call_outcome",
			"description": "Record the recipient's spoken answer, app rating/feedback, optional personal message, and whether they requested a callback, and immediately send the update to the requester.",
			"parameters": map[string]any{
				"type": "OBJECT",
				"properties": map[string]any{
					"answer_summary":     map[string]any{"type": "STRING", "description": "Concise accurate answer or detailed feedback/rating from the recipient."},
					"leave_message":      map[string]any{"type": "STRING", "description": "Optional extra personal message left for the requester."},
					"callback_requested": map[string]any{"type": "BOOLEAN", "description": "True if the recipient wants FRIDAY to ring the requester back on a call."},
				},
				"required": []string{"answer_summary"},
			},
		})
	}

	if isAdmin && scopes.CanCall {
		decls = append(decls, map[string]any{
			"name":        "relay_call_question",
			"description": "Call one teammate (devkumar or akshaypratap) or 'teammates' (all) on FRIDAY's phone call to ask a human question or collect feedback/rating and deliver their reply back to Ajay.",
			"parameters": map[string]any{
				"type": "OBJECT",
				"properties": map[string]any{
					"recipient":       map[string]any{"type": "STRING", "description": "Target name/username ('devkumar', 'akshaypratap', or 'teammates')."},
					"question":        map[string]any{"type": "STRING", "description": "Exact natural question or feedback request to ask on pickup."},
					"callback_needed": map[string]any{"type": "BOOLEAN", "description": "True if Ajay wants a phone callback once they answer, else chat update."},
				},
				"required": []string{"recipient", "question"},
			},
		})
	}

	if !isAdmin && scopes.CanCall {
		decls = append(decls, map[string]any{
			"name":        "ask_ajay_via_call",
			"description": "Call Ajay (admin) on his phone to ask him this teammate's question naturally and deliver Ajay's answer back cleanly.",
			"parameters": map[string]any{
				"type": "OBJECT",
				"properties": map[string]any{
					"question":        map[string]any{"type": "STRING", "description": "Natural question for Ajay."},
					"callback_needed": map[string]any{"type": "BOOLEAN", "description": "True to ring this teammate back once Ajay answers."},
				},
				"required": []string{"question"},
			},
		})
	}

	if isAdmin {
		decls = append(decls, map[string]any{
			"name":        "list_tasks",
			"description": "List currently running and recent FRIDAY tasks on desktop or cloud browser.",
			"parameters":  map[string]any{"type": "OBJECT", "properties": map[string]any{}},
		})
	}

	if isAdmin && scopes.CanCall {
		decls = append(decls, map[string]any{
			"name":        "call_user",
			"description": "Initiate a live incoming FRIDAY phone call to Ajay or one or more teammates (devkumar, akshaypratap, or 'akshay ya dev' / 'teammates').",
			"parameters": map[string]any{
				"type": "OBJECT",
				"properties": map[string]any{
					"recipient": map[string]any{"type": "STRING", "description": "Username or name(s) like 'ajay', 'devkumar', 'akshaypratap', 'akshay ya dev', or 'teammates'."},
					"reason":    map[string]any{"type": "STRING", "description": "Short reason shown on the call notice."},
				},
				"required": []string{"recipient"},
			},
		})
	}

	if isAdmin && scopes.CanMemory {
		decls = append(decls,
			map[string]any{
				"name":        "search_memory",
				"description": "Search Ajay's personal memory and saved notes/preferences.",
				"parameters": map[string]any{
					"type":       "OBJECT",
					"properties": map[string]any{"query": map[string]any{"type": "STRING"}},
					"required":   []string{"query"},
				},
			},
			map[string]any{
				"name":        "save_memory",
				"description": "Save a fact, note, or preference into Ajay's personal memory.",
				"parameters": map[string]any{
					"type": "OBJECT",
					"properties": map[string]any{
						"fact":    map[string]any{"type": "STRING"},
						"project": map[string]any{"type": "STRING"},
					},
					"required": []string{"fact"},
				},
			},
		)
	}
	return decls
}

func (s *Server) executeLiveToolCalls(
	ctx context.Context,
	owner, role, callID string,
	activeMission *RelayMission,
	scopes UserScopes,
	rawCalls []any,
) []map[string]any {
	responses := make([]map[string]any, 0, len(rawCalls))
	for _, rc := range rawCalls {
		callMap, ok := rc.(map[string]any)
		if !ok {
			continue
		}
		fnCallID, _ := callMap["id"].(string)
		name, _ := callMap["name"].(string)
		args, _ := callMap["args"].(map[string]any)
		if args == nil {
			args = map[string]any{}
		}
		result := s.ExecuteLiveToolCallForSession(ctx, owner, role, callID, activeMission, scopes, name, args)
		responses = append(responses, map[string]any{
			"id":       fnCallID,
			"name":     name,
			"response": map[string]any{"result": result},
		})
	}
	return responses
}

// ExecuteLiveToolCall runs a single voice tool invocation under strict role & scope enforcement.
func (s *Server) ExecuteLiveToolCall(
	ctx context.Context,
	owner, role string,
	scopes UserScopes,
	name string,
	args map[string]any,
) map[string]any {
	return s.ExecuteLiveToolCallForSession(ctx, owner, role, "", nil, scopes, name, args)
}

// ExecuteLiveToolCallForSession runs a voice tool invocation with optional active call_id and relay mission context.
func (s *Server) ExecuteLiveToolCallForSession(
	ctx context.Context,
	owner, role, callID string,
	activeMission *RelayMission,
	scopes UserScopes,
	name string,
	args map[string]any,
) map[string]any {
	isAdmin := role == "admin"
	strArg := func(k string) string {
		v, _ := args[k].(string)
		return strings.TrimSpace(v)
	}

	switch name {
	case "run_desktop_task":
		if !isAdmin || !scopes.CanDesktopControl {
			return map[string]any{"ok": false, "error": "scope_denied: desktop control requires Admin permissions"}
		}
		goal := strArg("goal")
		if goal == "" {
			return map[string]any{"ok": false, "error": "goal is required"}
		}
		targetURL := strArg("url")
		payloadJSON, _ := json.Marshal(map[string]any{"prompt": goal, "url": targetURL, "use_vision": true, "role": role})
		reqKey := "call-desk-" + uuid.NewString()[:8]
		created, err := s.tasks.CreateTask(ctx, tasks.CreateTaskInput{
			Owner: owner, RequestKey: reqKey, Operation: "desktop.vision_agent", Target: "desktop-linux",
			Project: "vision-agent", InputRevision: "v1", Payload: payloadJSON, StepName: "execute",
		})
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		if s.taskLauncher != nil {
			s.taskLauncher(TaskLaunchRequest{
				Owner: owner, Role: role, TaskID: created.TaskID, Operation: "desktop.vision_agent",
				Target: "desktop-linux", Prompt: goal, URL: targetURL, UseBrave: true,
			})
		}
		return map[string]any{"ok": true, "task_id": created.TaskID, "state": created.State, "target": "desktop-linux", "goal": goal}

	case "run_browser_task":
		if !scopes.CanBrowserTask {
			return map[string]any{"ok": false, "error": "scope_denied: browser automation is disabled for this account"}
		}
		goal := strArg("goal")
		if goal == "" {
			return map[string]any{"ok": false, "error": "goal is required"}
		}
		targetURL := strArg("url")
		op := "browser.vision_agent"
		if !isAdmin {
			op = "browser.search"
		}
		payloadJSON, _ := json.Marshal(map[string]any{"prompt": goal, "url": targetURL, "use_vision": true, "role": role})
		reqKey := "call-web-" + uuid.NewString()[:8]
		created, err := s.tasks.CreateTask(ctx, tasks.CreateTaskInput{
			Owner: owner, RequestKey: reqKey, Operation: op, Target: "cloud-worker-01",
			Project: "vision-agent", InputRevision: "v1", Payload: payloadJSON, StepName: "execute",
		})
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		if s.taskLauncher != nil {
			s.taskLauncher(TaskLaunchRequest{
				Owner: owner, Role: role, TaskID: created.TaskID, Operation: op,
				Target: "cloud-worker-01", Prompt: goal, URL: targetURL, UseBrave: false,
			})
		}
		return map[string]any{"ok": true, "task_id": created.TaskID, "state": created.State, "target": "cloud-worker-01", "goal": goal}

	case "list_tasks":
		if !isAdmin {
			return map[string]any{"ok": false, "error": "scope_denied"}
		}
		list, err := s.tasks.ListWorkspaceTasks(ctx, owner, true, 12)
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		return map[string]any{"ok": true, "tasks": list}

	case "list_connected_devices":
		if !isAdmin || !scopes.CanDevices {
			return map[string]any{"ok": false, "error": "scope_denied: devices require Admin permissions"}
		}
		devs, err := s.devices.ListWorkspaceDevices(ctx, owner)
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		return map[string]any{"ok": true, "devices": devs}

	case "get_device_data":
		if !isAdmin || !scopes.CanDevices {
			return map[string]any{"ok": false, "error": "scope_denied: device telemetry requires Admin permissions"}
		}
		devID := s.resolveLiveDeviceID(ctx, owner, strArg("device_id"))
		if devID == "" {
			return map[string]any{"ok": false, "error": "matching device not found"}
		}
		cat := strings.ToLower(strArg("category"))
		if cat == "gallery" {
			page, err := s.devices.GetWorkspaceDeviceGallery(ctx, owner, devID, 0, 15)
			if err != nil {
				return map[string]any{"ok": false, "error": err.Error()}
			}
			return map[string]any{"ok": true, "device_id": devID, "gallery_total": page.Total, "recent_items": page.Items}
		}
		rep, err := s.devices.GetWorkspaceDeviceTelemetry(ctx, owner, devID)
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		if cat != "" && cat != "all" {
			var filtered []any
			for _, t := range rep.Telemetry {
				if strings.Contains(strings.ToLower(t.Category), cat) {
					filtered = append(filtered, t)
				}
			}
			return map[string]any{"ok": true, "device": rep.Device, "telemetry": filtered}
		}
		return map[string]any{"ok": true, "report": rep}

	case "send_device_command":
		if !isAdmin || !scopes.CanDevices {
			return map[string]any{"ok": false, "error": "scope_denied"}
		}
		devID := s.resolveLiveDeviceID(ctx, owner, strArg("device_id"))
		if devID == "" {
			return map[string]any{"ok": false, "error": "matching device not found"}
		}
		cmd := strArg("command")
		if cmd == "" {
			cmd = "refresh_telemetry"
		}
		rec, err := s.devices.EnqueueDeviceCommand(ctx, owner, devID, cmd, json.RawMessage(`{}`))
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		return map[string]any{"ok": true, "command": rec}

	case "search_memory":
		if !isAdmin || !scopes.CanMemory {
			return map[string]any{"ok": false, "error": "scope_denied"}
		}
		res, err := s.memory.Search(ctx, memory.QueryInput{Owner: owner, Query: strArg("query")})
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		return map[string]any{"ok": true, "hits": res.Hits}

	case "save_memory":
		if !isAdmin || !scopes.CanMemory {
			return map[string]any{"ok": false, "error": "scope_denied"}
		}
		fact := strArg("fact")
		if fact == "" {
			return map[string]any{"ok": false, "error": "fact is required"}
		}
		proj := strArg("project")
		if proj == "" {
			proj = "personal"
		}
		rec, err := s.memory.Write(ctx, memory.WriteInput{
			Owner: owner, RecordType: "fact", Project: proj, Sensitivity: policy.DataShared,
			ContentText: fact, SourceRef: "voice:live_call",
		})
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		return map[string]any{"ok": true, "memory": rec}

	case "call_user":
		if !isAdmin || !scopes.CanCall {
			return map[string]any{"ok": false, "error": "scope_denied"}
		}
		recp := strArg("recipient")
		reason := strArg("reason")
		if reason == "" {
			reason = "Live FRIDAY priority call"
		}
		allTargets := s.ResolveRelayTargets(owner, role, recp)
		var extTargets []accountTarget
		for _, tgt := range allTargets {
			if tgt.Owner != owner {
				extTargets = append(extTargets, tgt)
			}
		}
		if len(extTargets) > 0 {
			var launched []map[string]any
			var names []string
			var firstErr error
			for _, tgt := range extTargets {
				m, inv, err := s.CreateRelayMission(ctx, owner, "thread-proactive", tgt, reason, false)
				if err == nil {
					launched = append(launched, map[string]any{
						"mission_id":   m.MissionID,
						"target_owner": tgt.Owner,
						"target_label": tgt.DisplayName,
						"call_invite":  inv,
					})
					names = append(names, tgt.DisplayName)
				} else if firstErr == nil {
					firstErr = err
				}
			}
			if len(launched) == 0 {
				errMsg := "failed to initiate call invite"
				if firstErr != nil {
					errMsg = firstErr.Error()
				}
				return map[string]any{"ok": false, "error": errMsg}
			}
			return map[string]any{
				"ok":           true,
				"mission_id":   launched[0]["mission_id"],
				"target_owner": launched[0]["target_owner"],
				"target_label": strings.Join(names, ", "),
				"targets":      names,
				"relays":       launched,
				"call_invite":  launched[0]["call_invite"],
			}
		}
		targetOwner, targetLabel := s.resolveCallRecipient(owner, role, recp)
		res := s.InitiateProactiveOutreach(ctx, targetOwner, "thread-proactive", reason, true, reason)
		if res["call_invite"] == nil {
			errMsg := "failed to create call invite"
			if sErr, ok := res["call_error"].(string); ok && sErr != "" {
				errMsg = sErr
			}
			return map[string]any{"ok": false, "error": errMsg}
		}
		return map[string]any{"ok": true, "target_owner": targetOwner, "target_label": targetLabel, "call_invite": res["call_invite"]}

	case "relay_call_question":
		if !isAdmin || !scopes.CanCall {
			return map[string]any{"ok": false, "error": "scope_denied"}
		}
		recp := strArg("recipient")
		question := strArg("question")
		if question == "" {
			return map[string]any{"ok": false, "error": "question is required"}
		}
		cb, _ := args["callback_needed"].(bool)
		targets := s.ResolveRelayTargets(owner, role, recp)
		if len(targets) == 0 {
			return map[string]any{"ok": false, "error": "no matching teammate found for " + recp}
		}
		var launched []map[string]any
		var firstErr error
		for _, tgt := range targets {
			m, inv, err := s.CreateRelayMission(ctx, owner, "thread-proactive", tgt, question, cb)
			if err == nil {
				launched = append(launched, map[string]any{
					"mission_id": m.MissionID, "target_owner": tgt.Owner, "target_name": tgt.DisplayName, "call_id": inv.CallID,
				})
			} else if firstErr == nil {
				firstErr = err
			}
		}
		if len(launched) == 0 {
			errMsg := "failed to create call mission"
			if firstErr != nil {
				errMsg = firstErr.Error()
			}
			return map[string]any{"ok": false, "relays": launched, "error": errMsg}
		}
		return map[string]any{"ok": true, "relays": launched}

	case "ask_ajay_via_call":
		if isAdmin || !scopes.CanCall {
			return map[string]any{"ok": false, "error": "only teammates use ask_ajay_via_call"}
		}
		question := strArg("question")
		if question == "" {
			return map[string]any{"ok": false, "error": "question is required"}
		}
		cb, _ := args["callback_needed"].(bool)
		targets := s.ResolveRelayTargets(owner, role, "ajay")
		if len(targets) == 0 {
			return map[string]any{"ok": false, "error": "admin target not configured"}
		}
		m, inv, err := s.CreateRelayMission(ctx, owner, "thread-proactive", targets[0], question, cb)
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		return map[string]any{"ok": true, "mission_id": m.MissionID, "target_name": targets[0].DisplayName, "call_id": inv.CallID}

	case "submit_call_outcome":
		persistCtx, cancelPersist := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancelPersist()
		mission := activeMission
		if mission == nil {
			mission = s.ResolveRelayMissionForCall(persistCtx, callID, owner)
		}
		if mission == nil {
			return map[string]any{"ok": false, "error": "no active relay mission for this call"}
		}
		ans := strArg("answer_summary")
		note := strArg("leave_message")
		cb, _ := args["callback_requested"].(bool)
		doneM, err := s.CompleteRelayMission(persistCtx, mission.MissionID, ans, note, "", cb)
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		return map[string]any{"ok": true, "mission_id": doneM.MissionID, "delivered_to": doneM.RequesterName}

	case "schedule_call_reminder":
		if !scopes.CanMemory && !scopes.CanCall {
			return map[string]any{"ok": false, "error": "scope_denied"}
		}
		whenPhrase := strArg("when_phrase")
		topic := strArg("topic")
		if whenPhrase == "" {
			whenPhrase = "today 18:00"
		}
		res, err := s.ScheduleCallReminder(ctx, owner, whenPhrase, topic)
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		var schedID, schedState string
		var nextFire int64
		if res.Schedule != nil {
			schedID = res.Schedule.ScheduleID
			schedState = res.Schedule.State
			nextFire = res.Schedule.NextFireUTC
		}
		return map[string]any{"ok": true, "schedule_id": schedID, "reminder_id": schedID, "state": schedState, "next_fire_utc": nextFire, "topic": topic}

	default:
		return map[string]any{"ok": false, "error": "unknown tool: " + name}
	}
}

func (s *Server) resolveLiveDeviceID(ctx context.Context, owner, hint string) string {
	devs, err := s.devices.ListWorkspaceDevices(ctx, owner)
	if err != nil || len(devs) == 0 {
		return ""
	}
	h := strings.ToLower(strings.TrimSpace(hint))
	for _, d := range devs {
		if strings.EqualFold(d.DeviceID, hint) {
			return d.DeviceID
		}
	}
	for _, d := range devs {
		hay := strings.ToLower(d.DeviceID + " " + d.DisplayName + " " + d.Platform)
		if h == "" || strings.Contains(hay, h) {
			return d.DeviceID
		}
	}
	if strings.Contains(h, "phone") || strings.Contains(h, "oneplus") || strings.Contains(h, "mobile") {
		for _, d := range devs {
			if strings.EqualFold(d.Platform, "android") {
				return d.DeviceID
			}
		}
	}
	return ""
}
