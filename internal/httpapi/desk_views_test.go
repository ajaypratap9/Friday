package httpapi

import "testing"

func TestDeskRolesOnlyOnCurrentScopedAdminCall(t *testing.T) {
	command := map[string]any{"preview": "left", "controls": "laptop"}
	scopes := UserScopes{CanDesktopControl: true}
	for _, r := range []map[string]any{
		deskViewRequest(false, scopes, "desk/one", command),
		deskViewRequest(true, UserScopes{}, "desk/one", command),
		deskViewRequest(true, scopes, "phone", command),
		deskViewRequest(true, scopes, "desk/one", map[string]any{"preview": "left", "controls": "laptop", "window": "other"}),
		deskViewRequest(true, scopes, "desk/one", map[string]any{"preview": "open app", "controls": "laptop"}),
	} {
		if r["ok"] != false {
			t.Fatal("invalid assignment accepted")
		}
	}
	result := deskViewRequest(true, scopes, "desk/one", command)
	if result["state"] != "requested" || result["controls"] != "laptop" || result["task_id"] != nil {
		t.Fatal(result)
	}
}

func TestDeskWindowGuide(t *testing.T) {
	args := map[string]any{"direction": "left"}
	scopes := UserScopes{CanDesktopControl: true}
	for _, r := range []map[string]any{
		windowGuideRequest(false, scopes, "desk/a", args),
		windowGuideRequest(true, UserScopes{}, "desk/a", args),
		windowGuideRequest(true, scopes, "mobile", args),
		windowGuideRequest(true, scopes, "desk/a", map[string]any{"direction": "up"}),
		windowGuideRequest(true, scopes, "desk/a", map[string]any{"direction": "right", "cmd": "anything"}),
	} {
		if r["ok"] != false {
			t.Fatal(r)
		}
	}
	r := windowGuideRequest(true, scopes, "desk/a", args)
	if r["state"] != "guidance_requested" || r["task_id"] != nil {
		t.Fatal(r)
	}
}
