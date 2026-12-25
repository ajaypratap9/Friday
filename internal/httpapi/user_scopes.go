package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// UserScopes configures fine-grained capabilities per account ("har user ko need ke hisaab se").
type UserScopes struct {
	CanChat            bool `json:"can_chat"`
	CanCall            bool `json:"can_call"`
	CanBrowserTask     bool `json:"can_browser_task"`
	CanDesktopControl  bool `json:"can_desktop_control"`
	CanMemory          bool `json:"can_memory"`
	CanDevices         bool `json:"can_devices"`
	CanTakeover        bool `json:"can_takeover"`
	CanProactiveNotify bool `json:"can_proactive_notify"`
}

func defaultScopesForRole(role string) UserScopes {
	return DefaultScopesForRole(role)
}

// DefaultScopesForRole returns the baseline capabilities allowed for a role.
func DefaultScopesForRole(role string) UserScopes {
	if role == "admin" {
		return UserScopes{
			CanChat:            true,
			CanCall:            true,
			CanBrowserTask:     true,
			CanDesktopControl:  true,
			CanMemory:          true,
			CanDevices:         true,
			CanTakeover:        true,
			CanProactiveNotify: true,
		}
	}
	return UserScopes{
		CanChat:            true,
		CanCall:            true,
		CanBrowserTask:     true,
		CanDesktopControl:  false,
		CanMemory:          false,
		CanDevices:         false,
		CanTakeover:        false,
		CanProactiveNotify: true,
	}
}

func (s *Server) resolveUserScopes(ctx context.Context, username, role string) UserScopes {
	def := defaultScopesForRole(role)
	u := strings.ToLower(strings.TrimSpace(username))
	if u == "" {
		return def
	}
	var raw string
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT scopes_json FROM user_scopes WHERE username = ?`,
		u,
	).Scan(&raw)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			s.logger.Warn("resolve_user_scopes_err", "username", u, "err", err)
		}
		return def
	}
	var custom UserScopes
	if json.Unmarshal([]byte(raw), &custom) != nil {
		return def
	}
	if role == "admin" {
		custom.CanChat = true
		custom.CanDevices = true
	}
	return custom
}

func (s *Server) resolveCallerScopes(r *http.Request, owner, device, role string) UserScopes {
	username := owner
	if strings.Contains(device, ":") {
		username = strings.SplitN(device, ":", 2)[1]
	} else if strings.HasPrefix(owner, "team:") {
		username = strings.TrimPrefix(owner, "team:")
	}
	return s.resolveUserScopes(r.Context(), username, role)
}

func (s *Server) handleGetCallerScopes(w http.ResponseWriter, r *http.Request, owner, device, role string) {
	scopes := s.resolveCallerScopes(r, owner, device, role)
	writeJSON(w, http.StatusOK, map[string]any{
		"owner":  owner,
		"role":   role,
		"scopes": scopes,
	})
}

func (s *Server) handleListAllUserScopes(w http.ResponseWriter, r *http.Request, _ string, _ string) {
	type item struct {
		Username    string     `json:"username"`
		DisplayName string     `json:"display_name"`
		Owner       string     `json:"owner"`
		Role        string     `json:"role"`
		Scopes      UserScopes `json:"scopes"`
	}
	var list []item
	for _, acc := range s.accounts {
		role := acc.Role
		if role == "" {
			role = "admin"
		}
		list = append(list, item{
			Username:    acc.Username,
			DisplayName: acc.DisplayName,
			Owner:       acc.Owner,
			Role:        role,
			Scopes:      s.resolveUserScopes(r.Context(), acc.Username, role),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": list})
}

func (s *Server) handleUpdateUserScopes(w http.ResponseWriter, r *http.Request, _ string, _ string) {
	var body struct {
		Username string     `json:"username"`
		Scopes   UserScopes `json:"scopes"`
	}
	if !decodeBoundedJSON(w, r, &body) {
		return
	}
	u := strings.ToLower(strings.TrimSpace(body.Username))
	if u == "" {
		writeErr(w, http.StatusBadRequest, "INVALID_USER", "username is required")
		return
	}
	role := "teammate"
	for _, acc := range s.accounts {
		if strings.EqualFold(acc.Username, u) {
			role = acc.Role
			if role == "" {
				role = "admin"
			}
			break
		}
	}
	raw, _ := json.Marshal(body.Scopes)
	now := s.store.Clock().NowUnixMS()
	if _, err := s.store.Writer().ExecContext(
		r.Context(),
		`INSERT INTO user_scopes(username, role, scopes_json, updated_utc) VALUES (?, ?, ?, ?)
		 ON CONFLICT(username) DO UPDATE SET role = excluded.role, scopes_json = excluded.scopes_json, updated_utc = excluded.updated_utc`,
		u, role, string(raw), now,
	); err != nil {
		writeErr(w, http.StatusInternalServerError, "SCOPE_SAVE_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"username": u,
		"role":     role,
		"scopes":   s.resolveUserScopes(r.Context(), u, role),
	})
}
