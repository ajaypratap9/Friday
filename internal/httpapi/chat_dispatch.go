package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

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

type chatHistoryTurn struct {
	Role string `json:"role"` // "user" | "model"
	Text string `json:"text"`
}

type chatDispatchInput struct {
	ThreadID       string                    `json:"thread_id"`
	ThreadTitle    string                    `json:"thread_title"`
	ClientID       string                    `json:"client_id"`
	RequestID      string                    `json:"request_id"`
	Prompt         string                    `json:"prompt"`
	Purpose        string                    `json:"purpose"`
	PrivateSession bool                      `json:"private_session"`
	History        []chatHistoryTurn         `json:"history,omitempty"`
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

	var priorMsgs []chat.MessageRecord
	if !in.PrivateSession {
		priorMsgs, _ = s.chatSvc.ListThreadMessages(r.Context(), owner, threadID, 14)
	}

	var firstAttachmentName string
	if len(in.Attachments) > 0 {
		firstAttachmentName = strings.TrimSpace(in.Attachments[0].Name)
	}

	var userMsg *chat.MessageRecord
	if !in.PrivateSession && strings.TrimSpace(in.ClientID) != "" {
		msg, err := s.chatSvc.PostMessage(r.Context(), chat.PostMessageInput{
			Owner:        owner,
			SenderDevice: device,
			ThreadID:     threadID,
			ThreadTitle:  in.ThreadTitle,
			ClientID:     in.ClientID,
			ArtifactID:   firstAttachmentName,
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

	// Self-initiated proactive call or admin-initiated call to self / teammate ("call me" / "devkumar ko call karo")
	if decided.Route == "proactive_call" && scopes.CanCall {
		targetOwner, targetLabel := s.resolveCallRecipient(owner, role, prompt)
		outThread := threadID
		if targetOwner != owner {
			outThread = "thread-proactive"
		}
		outMsg := "Initiating a live voice call with you now."
		reply := "Calling your phone now..."
		if targetOwner != owner && targetLabel != "" {
			outMsg = "FRIDAY is calling " + targetLabel + " now."
			reply = "Calling " + targetLabel + "'s phone now..."
		}
		res := s.InitiateProactiveOutreach(r.Context(), targetOwner, outThread, outMsg, true, prompt)
		if targetOwner != owner {
			_ = s.persistAIReply(r, in.PrivateSession, owner, threadID, reqID, "friday-proactive", reply)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"request_id":     reqID,
			"action_type":    "proactive_call",
			"intent_summary": "proactive_call",
			"target_owner":   targetOwner,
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

	// Inject persistent memory facts & thread-bound prior image/document context cleanly.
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
		} else if recentMem, err := s.memory.Search(r.Context(), memory.QueryInput{Owner: owner, Query: ""}); err == nil && len(recentMem.Hits) > 0 {
			max := len(recentMem.Hits)
			if max > 4 {
				max = 4
			}
			for _, h := range recentMem.Hits[:max] {
				raw.ContextItems = append(raw.ContextItems, policy.ContextItem{
					Kind:      "fact",
					DataClass: policy.DataShared,
					Text:      h.Record.ContentText,
					SourceRef: h.Record.SourceRef,
				})
			}
		}
	}

	// Feed multi-turn conversation history (including prior image/file notes) into Gemini/Groq context!
	for _, m := range priorMsgs {
		if userMsg != nil && m.MessageID == userMsg.MessageID {
			continue
		}
		txt := strings.TrimSpace(m.Body)
		if m.ArtifactID != "" {
			txt = "[Attached Image/File: " + m.ArtifactID + "] " + txt
		}
		if txt == "" {
			continue
		}
		kind := "history_user"
		if strings.HasPrefix(strings.ToLower(m.SenderDevice), "friday-ai") {
			kind = "history_model"
		}
		raw.ContextItems = append(raw.ContextItems, policy.ContextItem{
			Kind:      kind,
			DataClass: policy.DataShared,
			Text:      txt,
			SourceRef: m.MessageID,
		})
	}
	if in.PrivateSession {
		for _, h := range in.History {
			txt := strings.TrimSpace(h.Text)
			if txt == "" {
				continue
			}
			kind := "history_user"
			if strings.EqualFold(h.Role, "model") || strings.EqualFold(h.Role, "assistant") {
				kind = "history_model"
			}
			raw.ContextItems = append(raw.ContextItems, policy.ContextItem{
				Kind:      kind,
				DataClass: policy.DataShared,
				Text:      txt,
			})
		}
	}

	res := s.router.Route(r.Context(), raw)
	tag := res.Model
	if tag == "" {
		tag = string(res.Role)
	}
	aiMsg := s.persistAIReply(r, in.PrivateSession, owner, threadID, reqID, tag, res.VisibleText)

	// Persist visual attachment digest & durable user memory asynchronously (never on Private Session or Teammate).
	if isAdmin && !in.PrivateSession && scopes.CanMemory && res.ErrorCode == "" && strings.TrimSpace(res.VisibleText) != "" {
		if len(in.Attachments) > 0 {
			attSummary := firstAttachmentName
			if attSummary == "" {
				attSummary = "attachment"
			}
			replyDigest := strings.TrimSpace(res.VisibleText)
			if len(replyDigest) > 420 {
				replyDigest = replyDigest[:420] + "..."
			}
			_, _ = s.memory.Write(r.Context(), memory.WriteInput{
				Owner:       owner,
				RecordType:  memory.TypeEpisode,
				Project:     "chat:" + threadID,
				Sensitivity: policy.DataShared,
				ContentText: "Shared " + attSummary + " in chat: " + replyDigest,
				SourceRef:   "chat:" + threadID,
			})
		} else if s.isLiveModelMode() && len(prompt) >= 18 {
			s.extractAndSaveMemoryAsync(owner, threadID, prompt, res.VisibleText)
		}
	}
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

func (s *Server) extractAndSaveMemoryAsync(owner, threadID, prompt, reply string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		memPrompt := "Extract AT MOST ONE durable personal fact, preference, name, goal, or instruction from this user message ONLY if worth remembering long-term. Ignore greetings, simple Q&A, and one-off commands.\n" +
			`Return JSON only: {"save":true,"fact":"concise 1-sentence third-person fact"} or {"save":false}` + "\n" +
			"User: " + prompt + "\nAssistant summary: " + reply
		out := s.router.Route(ctx, policy.RawModelRequest{
			RequestID:     "memx-" + uuid.NewString()[:8],
			Owner:         owner,
			Purpose:       policy.PurposeClassification,
			Modality:      policy.ModalityText,
			Sensitivity:   policy.DataShared,
			ProviderGrant: true,
			Prompt:        memPrompt,
		})
		raw := strings.TrimSpace(out.VisibleText)
		raw = strings.TrimPrefix(raw, "```json")
		raw = strings.TrimPrefix(raw, "```")
		raw = strings.TrimSuffix(raw, "```")
		raw = strings.TrimSpace(raw)
		var parsed struct {
			Save bool   `json:"save"`
			Fact string `json:"fact"`
		}
		if err := json.Unmarshal([]byte(raw), &parsed); err == nil && parsed.Save && strings.TrimSpace(parsed.Fact) != "" {
			_, _ = s.memory.Write(ctx, memory.WriteInput{
				Owner:       owner,
				RecordType:  "fact",
				Project:     "personal",
				Sensitivity: policy.DataShared,
				ContentText: strings.TrimSpace(parsed.Fact),
				SourceRef:   "auto:" + threadID,
			})
		}
	}()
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

	if strings.EqualFold(explicitPurpose, "desktop_task") {
		return intentDecision{Route: "desktop", Goal: prompt, TargetURL: urlMatch}
	}
	if strings.EqualFold(explicitPurpose, "browser_task") {
		return intentDecision{Route: "browser", Goal: prompt, TargetURL: urlMatch}
	}
	forceTask := strings.EqualFold(explicitPurpose, "task_dispatch")

	// Fast proactive call cue (self or teammate call request)
	if containsAny(lower, "call me right now", "call me now", "mujhe call", "teammate ko call", "devkumar ko call", "dev kumar ko call", "dev ko call", "akshay ko call", "akshaypratap ko call", "call dev", "call akshay", "phone me now", "mobile par call", "phone par call", "call my mobile", "call my phone", "call on my mobile", "call on my phone", "ring my phone") {
		return intentDecision{Route: "proactive_call", Goal: prompt}
	}
	// Explicit memory save cue
	if !forceTask && isAdmin && containsAny(lower, "remember that", "remember this", "yaad rakhna", "save to memory") {
		return intentDecision{Route: "memory_save", Goal: prompt, MemoryFact: prompt}
	}

	// Deterministic rule routing when mock mode OR explicit manual task creation
	if s.router == nil || !s.isLiveModelMode() || forceTask {
		actionVerb := containsAny(lower, "open ", "launch ", "play ", "watch ", "use ", "control ", "search ", "browse ", "visit ", "click ", "type ", "kholo", "chalao")
		desktopHint := containsAny(lower, "desktop", "pc", "laptop", "screen", "brave", "cursor", "keyboard", "terminal", "files", "calculator", "vs code", "app")
		browserHint := urlMatch != "" || containsAny(lower, "browser", "website", "youtube", "web ", "chrome", "page", "cloud")
		if isAdmin && ((forceTask && !browserHint) || (actionVerb && desktopHint)) {
			return intentDecision{Route: "desktop", Goal: prompt, TargetURL: urlMatch}
		}
		if actionVerb && browserHint || forceTask {
			return intentDecision{Route: "browser", Goal: prompt, TargetURL: urlMatch}
		}
		return intentDecision{Route: "chat", Goal: prompt}
	}

	// Live LLM zero-hardcoding intent classification via Gemini
	clfPrompt := "Classify this user message into ONE JSON object only (no markdown).\n" +
		"Routes:\n" +
		`- "desktop": User wants FRIDAY to control their laptop/PC screen, open or operate Linux apps (Brave, Chrome, YouTube on PC, Files, Terminal, VS Code, Calculator, system UI, cursor, keyboard, folders, notifications on PC), or do ANY task on their computer/laptop.` + "\n" +
		`- "browser": User wants an isolated Cloud Browser task (browsing websites, searching the web in cloud browser, filling web forms in cloud browser) when laptop/PC desktop isn't requested.` + "\n" +
		`- "proactive_call": User explicitly wants FRIDAY to ring/call their phone right now.` + "\n" +
		`- "chat": Normal conversation, Q&A, coding help, formula, explaining an image/file, or follow-up questions in chat.` + "\n" +
		`Note: Manual Tasks tab requests always prefer "desktop" unless specifically requesting cloud browser.` + "\n" +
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
