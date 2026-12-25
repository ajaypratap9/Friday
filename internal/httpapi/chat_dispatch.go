package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/chat"
	"github.com/ajay/friday/internal/memory"
	"github.com/ajay/friday/internal/policy"
	"github.com/ajay/friday/internal/tasks"
)

// TaskLaunchRequest passes a newly dispatched chat-triggered task to a local runner when configured.
type TaskLaunchRequest struct {
	Owner     string
	Role      string
	TaskID    string
	Operation string
	Target    string
	Prompt    string
	URL       string
	UseBrave  bool
}

var urlExtractor = regexp.MustCompile(`https?://[^\s<>"']+`)

type chatDispatchInput struct {
	ThreadID       string                    `json:"thread_id"`
	ThreadTitle    string                    `json:"thread_title"`
	ClientID       string                    `json:"client_id"`
	RequestID      string                    `json:"request_id"`
	Prompt         string                    `json:"prompt"`
	Purpose        string                    `json:"purpose"`
	PrivateSession bool                      `json:"private_session"`
	Attachments    []policy.InlineAttachment `json:"attachments,omitempty"`
}

type intentDecision struct {
	Route      string `json:"route"` // "chat" | "browser" | "desktop" | "memory_save" | "proactive_call"
	Goal       string `json:"goal"`
	TargetURL  string `json:"target_url"`
	MemoryFact string `json:"memory_fact"`
}

func (s *Server) handleChatDispatch(w http.ResponseWriter, r *http.Request, owner, device, role string) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024*1024)
	var in chatDispatchInput
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_JSON", "invalid chat dispatch payload")
		return
	}
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		writeErr(w, http.StatusBadRequest, "INVALID_MESSAGE", "prompt is required")
		return
	}
	threadID := strings.TrimSpace(in.ThreadID)
	if threadID == "" {
		threadID = "thread-default"
	}
	reqID := strings.TrimSpace(in.RequestID)
	if reqID == "" {
		reqID = "chat-" + uuid.NewString()[:10]
	}

	scopes := s.resolveCallerScopes(r, owner, device, role)
	if !scopes.CanChat {
		writeErr(w, http.StatusForbidden, "SCOPE_FORBIDDEN", "chat capability disabled for this user")
		return
	}

	var userMsg *chat.MessageRecord
	if !in.PrivateSession && strings.TrimSpace(in.ClientID) != "" {
		msg, err := s.chatSvc.PostMessage(r.Context(), chat.PostMessageInput{
			Owner:        owner,
			SenderDevice: device,
			ThreadID:     threadID,
			ThreadTitle:  in.ThreadTitle,
			ClientID:     in.ClientID,
			Body:         prompt,
		})
		if err == nil {
			userMsg = &msg
		}
	}

	isAdmin := role == "admin"

	// Role-based access check for explicitly restricted Admin host/private requests
	if !scopes.CanDesktopControl && isRestrictedPrivateOrHostPrompt(prompt) {
		reply := "This action requires desktop/admin permissions (`can_desktop_control` / `can_devices`). You can chat, call FRIDAY, attach files, or ask me to run isolated browser tasks."
		aiMsg := s.persistAIReply(r, in.PrivateSession, owner, threadID, reqID, "policy", reply)
		writeJSON(w, http.StatusOK, map[string]any{
			"request_id":     reqID,
			"action_type":    "restricted",
			"intent_summary": "Permission required",
			"reply_text":     reply,
			"model":          "policy-guard",
			"role":           role,
			"browser_active": false,
			"user_message":   userMsg,
			"ai_message":     aiMsg,
		})
		return
	}

	decided := s.decideIntent(r.Context(), reqID, owner, prompt, in.Purpose, len(in.Attachments) > 0, isAdmin)

	// Optional explicit memory persistence (never persisted during Private Session)
	if !in.PrivateSession && decided.Route == "memory_save" && scopes.CanMemory && strings.TrimSpace(decided.MemoryFact) != "" {
		_, _ = s.memory.Write(r.Context(), memory.WriteInput{
			Owner:       owner,
			RecordType:  "fact",
			Project:     "personal",
			Sensitivity: policy.DataShared,
			ContentText: decided.MemoryFact,
			SourceRef:   "chat:" + threadID,
		})
	}

	// Self-initiated proactive call requested via chat ("call me ..." / "abhi call karo")
	if decided.Route == "proactive_call" && scopes.CanCall {
		res := s.InitiateProactiveOutreach(r.Context(), owner, threadID,
			"Initiating a live voice call with you now.", true, prompt)
		reply := "Calling your phone now..."
		writeJSON(w, http.StatusOK, map[string]any{
			"request_id":     reqID,
			"action_type":    "proactive_call",
			"intent_summary": "proactive_call",
			"reply_text":     reply,
			"model":          "friday-proactive",
			"role":           role,
			"browser_active": false,
			"call_invite":    res["call_invite"],
			"user_message":   userMsg,
			"ai_message":     res["message"],
		})
		return
	}

	if decided.Route == "desktop" || decided.Route == "browser" {
		useDesktop := decided.Route == "desktop" && scopes.CanDesktopControl
		if decided.Route == "desktop" && !scopes.CanDesktopControl {
			// If user doesn't have host desktop permission but asks for browser/web or lacks browser permission
			if !scopes.CanBrowserTask {
				reply := "Desktop or browser automation is disabled for your user scope."
				aiMsg := s.persistAIReply(r, in.PrivateSession, owner, threadID, reqID, "policy", reply)
				writeJSON(w, http.StatusOK, map[string]any{
					"request_id": reqID, "action_type": "restricted", "reply_text": reply,
					"model": "policy-guard", "role": role, "browser_active": false, "user_message": userMsg, "ai_message": aiMsg,
				})
				return
			}
		}

		op := "browser.vision_agent"
		target := "cloud-worker-01"
		actionType := "browser_task"
		if useDesktop {
			op = "desktop.vision_agent"
			target = "desktop-linux"
			actionType = "desktop_vision"
		} else if !isAdmin {
			op = "browser.search"
			target = "cloud-worker-01"
		}

		goalText := decided.Goal
		if strings.TrimSpace(goalText) == "" {
			goalText = prompt
		}
		targetURL := decided.TargetURL

		payloadJSON, _ := json.Marshal(map[string]any{
			"prompt":     goalText,
			"url":        targetURL,
			"use_vision": true,
			"role":       role,
		})
		created, err := s.tasks.CreateTask(r.Context(), tasks.CreateTaskInput{
			Owner:         owner,
			RequestKey:    "chat-task-" + reqID,
			Operation:     op,
			Target:        target,
			Project:       "vision-agent",
			InputRevision: "v1",
			Payload:       payloadJSON,
			StepName:      "execute",
		})
		if err != nil {
			s.writeTaskErr(w, err)
			return
		}

		if s.taskLauncher != nil {
			s.taskLauncher(TaskLaunchRequest{
				Owner:     owner,
				Role:      role,
				TaskID:    created.TaskID,
				Operation: op,
				Target:    target,
				Prompt:    goalText,
				URL:       targetURL,
				UseBrave:  useDesktop,
			})
		}

		statusLine := "## Live Browser Vision Agent (`" + created.TaskID + "`)\nInspecting pages visually and performing your task now."
		if useDesktop {
			statusLine = "## Live Desktop Vision Agent (`" + created.TaskID + "`)\nObserving your Linux screen visually and controlling the cursor & keyboard to complete your task."
		}
		aiMsg := s.persistAIReply(r, in.PrivateSession, owner, threadID, reqID, op, statusLine)
		writeJSON(w, http.StatusOK, map[string]any{
			"request_id":     reqID,
			"action_type":    actionType,
			"intent_summary": op,
			"reply_text":     statusLine,
			"model":          op,
			"role":           role,
			"task_id":        created.TaskID,
			"task_state":     created.State,
			"browser_active": true,
			"origin_url":     targetURL,
			"user_message":   userMsg,
			"ai_message":     aiMsg,
		})
		return
	}

	if s.router == nil {
		writeErr(w, http.StatusServiceUnavailable, "ROUTER_NOT_CONFIGURED", "model router is disabled")
		return
	}

	purpose := policy.PurposeSimpleQA
	modality := policy.ModalityText
	for _, a := range in.Attachments {
		if a.Base64Data != "" && !strings.HasPrefix(strings.ToLower(a.MimeType), "text/") {
			modality = policy.ModalityMultimodal
			purpose = policy.PurposeMultimodal
			break
		}
	}
	if scopes.CanDesktopControl && modality == policy.ModalityText &&
		(strings.Contains(strings.ToLower(prompt), "code") || strings.Contains(strings.ToLower(prompt), "plan")) {
		purpose = policy.PurposeComplexPlan
	}

	raw := policy.RawModelRequest{
		RequestID:     reqID,
		Owner:         owner,
		Purpose:       purpose,
		Modality:      modality,
		Sensitivity:   policy.DataShared,
		ProviderGrant: true,
		ReadOnly:      !isAdmin,
		Prompt:        prompt,
		Attachments:   in.Attachments,
	}
	if scopes.CanMemory && !in.PrivateSession {
		if memRes, err := s.memory.Search(r.Context(), memory.QueryInput{Owner: owner, Query: prompt}); err == nil && len(memRes.Hits) > 0 {
			max := len(memRes.Hits)
			if max > 4 {
				max = 4
			}
			for _, h := range memRes.Hits[:max] {
				raw.ContextItems = append(raw.ContextItems, policy.ContextItem{
					Kind:      "fact",
					DataClass: policy.DataShared,
					Text:      h.Record.ContentText,
					SourceRef: h.Record.SourceRef,
				})
			}
		}
	}

	res := s.router.Route(r.Context(), raw)
	tag := res.Model
	if tag == "" {
		tag = string(res.Role)
	}
	aiMsg := s.persistAIReply(r, in.PrivateSession, owner, threadID, reqID, tag, res.VisibleText)
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id":     reqID,
		"action_type":    "chat",
		"intent_summary": "conversation",
		"reply_text":     res.VisibleText,
		"model":          res.Model,
		"role":           res.Role,
		"fallback_used":  res.FallbackUsed,
		"browser_active": false,
		"error_code":     res.ErrorCode,
		"user_message":   userMsg,
		"ai_message":     aiMsg,
	})
}

func (s *Server) persistAIReply(r *http.Request, privateSession bool, owner, threadID, reqID, modelTag, text string) *chat.MessageRecord {
	if privateSession || strings.TrimSpace(text) == "" {
		return nil
	}
	msg, err := s.chatSvc.PostMessage(r.Context(), chat.PostMessageInput{
		Owner:        owner,
		SenderDevice: "friday-ai (" + modelTag + ")",
		ThreadID:     threadID,
		ClientID:     "ai-" + reqID,
		Body:         text,
	})
	if err != nil {
		return nil
	}
	return &msg
}

func (s *Server) decideIntent(ctx context.Context, reqID, owner, prompt, explicitPurpose string, hasAttachment, isAdmin bool) intentDecision {
	if strings.TrimSpace(prompt) == "__interactive__" {
		return intentDecision{Route: "browser", Goal: "__interactive__", TargetURL: "https://duckduckgo.com"}
	}
	if hasAttachment || strings.EqualFold(explicitPurpose, "chat_only") {
		return intentDecision{Route: "chat", Goal: prompt}
	}
	urlMatch := urlExtractor.FindString(prompt)
	lower := strings.ToLower(prompt)

	// Fast proactive call cue
	if containsAny(lower, "call me right now", "call me now", "mujhe call karo", "phone me now") {
		return intentDecision{Route: "proactive_call", Goal: prompt}
	}
	// Explicit memory save cue
	if isAdmin && containsAny(lower, "remember that", "remember this", "yaad rakhna", "save to memory") {
		return intentDecision{Route: "memory_save", Goal: prompt, MemoryFact: prompt}
	}

	// Deterministic mock fallback for automated tests (never calls external live network)
	if s.router == nil || !s.isLiveModelMode() {
		actionVerb := containsAny(lower, "open ", "launch ", "play ", "watch ", "use ", "control ", "search ", "browse ", "visit ", "click ", "type ", "kholo", "chalao")
		desktopHint := containsAny(lower, "desktop", "pc", "laptop", "screen", "brave", "cursor", "keyboard", "terminal", "files", "calculator", "vs code", "app")
		browserHint := urlMatch != "" || containsAny(lower, "browser", "website", "youtube", "web ", "chrome", "page")
		if actionVerb && desktopHint {
			return intentDecision{Route: "desktop", Goal: prompt, TargetURL: urlMatch}
		}
		if actionVerb && browserHint {
			return intentDecision{Route: "browser", Goal: prompt, TargetURL: urlMatch}
		}
		return intentDecision{Route: "chat", Goal: prompt}
	}

	// Live LLM zero-hardcoding intent classification via Gemini
	clfPrompt := "Classify this user request into ONE JSON object only (no markdown).\n" +
		"Routes:\n" +
		`- "desktop": User wants FRIDAY to control their Linux PC/screen, open or interact with desktop apps (Brave, Chrome, Files, Terminal, VS Code, Calculator, system UI), move mouse/cursor/keyboard, or do multi-step desktop actions.` + "\n" +
		`- "browser": User specifically wants an isolated headless browser task (checking a public website, searching a web page, filling a form) without mentioning their laptop/PC apps.` + "\n" +
		`- "proactive_call": User explicitly wants FRIDAY to ring/call their phone right now.` + "\n" +
		`- "chat": Normal question, coding help, formula, reasoning, explanation, or conversation.` + "\n" +
		`Return JSON: {"route":"chat|browser|desktop|proactive_call","goal":"clean imperative goal","target_url":"optional https://... if explicitly mentioned"}` + "\n" +
		"User message: " + prompt

	res := s.router.Route(ctx, policy.RawModelRequest{
		RequestID:     "clf-" + reqID,
		Owner:         owner,
		Purpose:       policy.PurposeClassification,
		Modality:      policy.ModalityText,
		Sensitivity:   policy.DataShared,
		ProviderGrant: true,
		ReadOnly:      false,
		Prompt:        clfPrompt,
	})
	raw := strings.TrimSpace(res.VisibleText)
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(raw, "```")
	raw = strings.TrimSpace(raw)
	var out intentDecision
	if err := json.Unmarshal([]byte(raw), &out); err == nil && out.Route != "" {
		if out.TargetURL == "" {
			out.TargetURL = urlMatch
		}
		if out.Goal == "" {
			out.Goal = prompt
		}
		return out
	}
	return intentDecision{Route: "chat", Goal: prompt, TargetURL: urlMatch}
}

func (s *Server) isLiveModelMode() bool {
	return s.router != nil && s.router.Mode() == "live"
}

func isRestrictedPrivateOrHostPrompt(prompt string) bool {
	lower := strings.ToLower(prompt)
	return containsAny(lower,
		"my laptop", "ajay's laptop", "ajay laptop", "his desktop", "other devices",
		"connected devices", "show devices", "device data", "contacts of ajay",
		"ajay's memory", "private notes", "open brave on laptop", "brave on ajay",
		"control this pc", "control my pc",
	)
}

func containsAny(haystack string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}
