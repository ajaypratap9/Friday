package httpapi

import "strings"

// This desk-only hint selects FRIDAY views. It cannot move system windows,
// send mouse events, address another client or start a desktop task.
func deskViewDeclaration() map[string]any {
	selector := map[string]any{"type": "STRING", "enum": []string{"left", "right", "laptop", "external", "primary", "keep"}}
	return map[string]any{
		"name":        "arrange_desk_views",
		"description": "On explicit request, assign the current FRIDAY screen map's preview and controls. Use keep for an unspecified role. This changes the FRIDAY map only. Never claim a physical window moved.",
		"parameters": map[string]any{
			"type":       "OBJECT",
			"properties": map[string]any{"preview": selector, "controls": selector},
			"required":   []string{"preview", "controls"},
		},
	}
}

func deskViewRequest(admin bool, scopes UserScopes, channel string, args map[string]any) map[string]any {
	if !admin || !scopes.CanDesktopControl || !strings.HasPrefix(channel, "desk/") || len(channel) == 5 {
		return map[string]any{"ok": false, "error": "desk_session_required"}
	}
	allowed := map[string]bool{"left": true, "right": true, "laptop": true, "external": true, "primary": true, "keep": true}
	preview, _ := args["preview"].(string)
	controls, _ := args["controls"].(string)
	if len(args) != 2 || !allowed[preview] || !allowed[controls] || (preview == "keep" && controls == "keep") {
		return map[string]any{"ok": false, "error": "invalid_screen_roles"}
	}
	return map[string]any{"ok": true, "state": "requested", "preview": preview, "controls": controls,
		"note": "Check the local Screens tab. Placement is unconfirmed. System windows remain unchanged."}
}

func windowGuideDeclaration() map[string]any {
	return map[string]any{
		"name":        "guide_window_move",
		"description": "Only on an explicit request to move the currently focused window left or right. Show a local shortcut and check the destination. Never claim a move succeeded.",
		"parameters": map[string]any{"type": "OBJECT", "properties": map[string]any{
			"direction": map[string]any{"type": "STRING", "enum": []string{"left", "right"}},
		}, "required": []string{"direction"}},
	}
}

func windowGuideRequest(admin bool, scopes UserScopes, channel string, args map[string]any) map[string]any {
	direction, _ := args["direction"].(string)
	if !admin || !scopes.CanDesktopControl || !strings.HasPrefix(channel, "desk/") || len(channel) <= 5 ||
		len(args) != 1 || (direction != "left" && direction != "right") {
		return map[string]any{"ok": false, "error": "invalid_desk_window_request"}
	}
	return map[string]any{"ok": true, "state": "guidance_requested", "direction": direction,
		"note": "Keep the target window focused. Check the local shortcut hint. Placement is unconfirmed."}
}
