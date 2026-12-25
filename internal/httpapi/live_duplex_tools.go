package httpapi

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/memory"
	"github.com/ajay/friday/internal/policy"
	"github.com/ajay/friday/internal/tasks"
)

func buildLiveToolDeclarations(scopes UserScopes, isAdmin bool) []map[string]any {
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
			map[string]any{
				"name":        "call_user",
				"description": "Initiate a live incoming FRIDAY phone call to Ajay or a teammate (devkumar, akshaypratap).",
				"parameters": map[string]any{
					"type": "OBJECT",
					"properties": map[string]any{
						"recipient": map[string]any{"type": "STRING", "description": "Username or name like 'ajay', 'devkumar', or 'akshaypratap'."},
						"reason":    map[string]any{"type": "STRING", "description": "Short reason shown on the call notice."},
					},
					"required": []string{"recipient"},
				},
			},
		)
	}

	if isAdmin {
		decls = append(decls, map[string]any{
			"name":        "list_tasks",
			"description": "List currently running and recent FRIDAY tasks on desktop or cloud browser.",
			"parameters":  map[string]any{"type": "OBJECT", "properties": map[string]any{}},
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
			map[string]any{
				"name":        "call_user",
				"description": "Initiate a live incoming FRIDAY phone call to Ajay or a teammate (devkumar, akshaypratap).",
				"parameters": map[string]any{
					"type": "OBJECT",
					"properties": map[string]any{
						"recipient": map[string]any{"type": "STRING", "description": "Username or name like 'ajay', 'devkumar', or 'akshaypratap'."},
						"reason":    map[string]any{"type": "STRING", "description": "Short reason shown on the call notice."},
					},
					"required": []string{"recipient"},
				},
			},
		)
	}
	return decls
}

func (s *Server) executeLiveToolCalls(
	ctx context.Context,
	owner, role string,
	scopes UserScopes,
	rawCalls []any,
) []map[string]any {
	responses := make([]map[string]any, 0, len(rawCalls))
	for _, rc := range rawCalls {
		callMap, ok := rc.(map[string]any)
		if !ok {
			continue
		}
		callID, _ := callMap["id"].(string)
		name, _ := callMap["name"].(string)
		args, _ := callMap["args"].(map[string]any)
		if args == nil {
			args = map[string]any{}
		}
		result := s.ExecuteLiveToolCall(ctx, owner, role, scopes, name, args)
		responses = append(responses, map[string]any{
			"id":       callID,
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
		targetOwner, targetLabel := s.resolveCallRecipient(owner, role, recp)
		res := s.InitiateProactiveOutreach(ctx, targetOwner, "thread-proactive", reason, true, reason)
		return map[string]any{"ok": true, "target_owner": targetOwner, "target_label": targetLabel, "call_invite": res["call_invite"]}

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
