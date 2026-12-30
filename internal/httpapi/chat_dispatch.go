package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/calls"
	"github.com/ajay/friday/internal/chat"
	"github.com/ajay/friday/internal/memory"
	"github.com/ajay/friday/internal/policy"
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

var directWebQuery = regexp.MustCompile(`(?i)^(?:friday[, ]+)?(?:(?:get|read|show|check) (?:the )?(?:page )?(?:title|heading) (?:of |from )?https?://\S+|https?://\S+ (?:ka |ki )?(?:title|heading)(?: dikhao| batao)?)$`)
var directPCLaunch = regexp.MustCompile(`(?i)^(?:friday[, ]+)?(?:please )?(?:mere (?:pc|laptop) (?:par|pe) |on my (?:pc|laptop) )(?:(?:open|launch|start) [\w .+()-]{1,80}|[\w .+()-]{1,80} (?:kholo|open karo|chalao))$`)

var urlExtractor = regexp.MustCompile(`https?://[^\s<>"']+`)

type chatHistoryTurn struct {
	Role string `json:"role"` // "user" | "model"
	Text string `json:"text"`
}

type chatDispatchInput struct {
	SelectionToken string                    `json:"selection_token,omitempty"`
	ThreadID       string                    `json:"thread_id"`
	Project        string                    `json:"project,omitempty"`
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
		reqID = strings.TrimSpace(in.ClientID)
	}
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

	if isAdmin && !in.PrivateSession && len(in.Attachments) == 0 && refPrompt.MatchString(prompt) && !discussionOnly(prompt) {
		id, reply := s.referenceReply(r.Context(), owner, voiceTurn{Device: device, Thread: threadID, Project: in.Project, Text: prompt, Snapshot: in.SelectionToken})
		ai := s.persistAIReply(r, false, owner, threadID, reqID, "selection", reply)
		writeJSON(w, 200, map[string]any{"action_type": "chat", "task_id": id, "reply_text": reply, "ai_message": ai, "user_message": userMsg, "browser_active": false})
		return
	}
	if !in.PrivateSession && !strings.EqualFold(in.Purpose, "chat_only") && len(in.Attachments) == 0 && scopes.CanBrowserTask && repeatRequest.MatchString(prompt) && !discussionOnly(prompt) {
		id, err := s.repeat(r.Context(), owner, threadID, in.Project, "chat-"+reqID, prompt, device, in.SelectionToken)
		reply := "Ek active layout task select karo."
		if err == nil {
			reply = "Isi task mein width dobara check hogi. " + id
		}
		ai := s.persistAIReply(r, false, owner, threadID, reqID, "continuity", reply)
		writeJSON(w, 200, map[string]any{"action_type": "chat", "task_id": id, "reply_text": reply, "ai_message": ai, "user_message": userMsg, "browser_active": false})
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

	// Cross-user human relay call (Admin -> Dev/Akshay/teammates OR Teammate -> Ajay)
	if decided.Route == "relay_call" && scopes.CanCall {
		targets := s.ResolveRelayTargets(owner, role, prompt)
		if len(targets) == 0 && !isAdmin {
			targets = s.ResolveRelayTargets(owner, role, "ajay")
		}
		if len(targets) == 0 {
			reply := "Kis person ko call karke puchna hai ye clear nahi hua — kripya Dev Kumar, Akshay, ya teammates ka naam likhein."
			aiMsg := s.persistAIReply(r, in.PrivateSession, owner, threadID, reqID, "friday-relay", reply)
			writeJSON(w, http.StatusOK, map[string]any{
				"request_id": reqID, "action_type": "chat", "intent_summary": "relay_target_missing",
				"reply_text": reply, "model": "friday-relay", "role": role, "browser_active": false,
				"user_message": userMsg, "ai_message": aiMsg,
			})
			return
		}
		q := strings.TrimSpace(decided.Goal)
		if q == "" {
			q = prompt
		}
		var relays []RelayMission
		var invites []calls.CallRecord
		var names []string
		var firstErr error
		for _, tgt := range targets {
			m, inv, err := s.CreateRelayMission(r.Context(), owner, threadID, tgt, q, false)
			if err == nil {
				relays = append(relays, m)
				invites = append(invites, inv)
				names = append(names, tgt.DisplayName)
			} else if firstErr == nil {
				firstErr = err
			}
		}
		if len(invites) == 0 {
			errMsg := "call invite queue failed"
			if firstErr != nil {
				errMsg = firstErr.Error()
			}
			reply := fmt.Sprintf("Call connect nahi ho paayi (%s) — kripya dobara try karein.", errMsg)
			aiMsg := s.persistAIReply(r, in.PrivateSession, owner, threadID, reqID, "friday-relay", reply)
			writeJSON(w, http.StatusOK, map[string]any{
				"request_id": reqID, "action_type": "chat", "intent_summary": "relay_call_failed",
				"reply_text": reply, "model": "friday-relay", "role": role, "browser_active": false,
				"error": errMsg, "user_message": userMsg, "ai_message": aiMsg,
			})
			return
		}
		reply := fmt.Sprintf("%s ko call laga rahi hu — pickup hote hi main unse puch kar aapko isi chat mein exact reply bata dungi.", strings.Join(names, ", "))
		aiMsg := s.persistAIReply(r, in.PrivateSession, owner, threadID, reqID, "friday-relay", reply)
		if !in.PrivateSession {
			go s.analyzeAndPersistBehaviorAndCognee(context.Background(), owner, role, "Relay Request", "Asked "+strings.Join(names, ", ")+": "+q)
		}
		firstInvite := invites[0]
		writeJSON(w, http.StatusOK, map[string]any{
			"request_id":     reqID,
			"action_type":    "relay_call",
			"intent_summary": "relay_call",
			"reply_text":     reply,
			"model":          "friday-relay",
			"role":           role,
			"browser_active": false,
			"relays":         relays,
			"call_invite":    firstInvite,
			"call_invites":   invites,
			"user_message":   userMsg,
			"ai_message":     aiMsg,
		})
		return
	}

	// Self-initiated proactive call or admin-initiated call to self / teammate(s) ("call me" / "devkumar ko call karo" / "akshay ya dev ko call karo")
	if decided.Route == "proactive_call" && scopes.CanCall {
		var extTargets []accountTarget
		for _, tgt := range s.ResolveRelayTargets(owner, role, prompt) {
			if tgt.Owner != owner {
				extTargets = append(extTargets, tgt)
			}
		}
		if len(extTargets) > 0 {
			var relays []RelayMission
			var invites []calls.CallRecord
			var names []string
			var firstErr error
			for _, tgt := range extTargets {
				m, inv, mErr := s.CreateRelayMission(r.Context(), owner, threadID, tgt, prompt, false)
				if mErr == nil {
					relays = append(relays, m)
					invites = append(invites, inv)
					names = append(names, tgt.DisplayName)
				} else if firstErr == nil {
					firstErr = mErr
				}
			}
			if len(invites) == 0 {
				errMsg := "call invite failed"
				if firstErr != nil {
					errMsg = firstErr.Error()
				}
				reply := fmt.Sprintf("Call ring nahi bhej paayi (%s) — kripya dobara try karein.", errMsg)
				aiMsg := s.persistAIReply(r, in.PrivateSession, owner, threadID, reqID, "friday-relay", reply)
				writeJSON(w, http.StatusOK, map[string]any{
					"request_id": reqID, "action_type": "chat", "intent_summary": "proactive_call_failed",
					"reply_text": reply, "model": "friday-relay", "role": role, "browser_active": false,
					"error": errMsg, "user_message": userMsg, "ai_message": aiMsg,
				})
				return
			}
			reply := fmt.Sprintf("%s ko call laga rahi hu — pickup ke baad main aapko yahin update dungi.", strings.Join(names, ", "))
			aiMsg := s.persistAIReply(r, in.PrivateSession, owner, threadID, reqID, "friday-relay", reply)
			writeJSON(w, http.StatusOK, map[string]any{
				"request_id":     reqID,
				"action_type":    "relay_call",
				"intent_summary": "relay_call",
				"target_owner":   extTargets[0].Owner,
				"reply_text":     reply,
				"model":          "friday-relay",
				"role":           role,
				"browser_active": false,
				"relays":         relays,
				"call_invite":    invites[0],
				"call_invites":   invites,
				"user_message":   userMsg,
				"ai_message":     aiMsg,
			})
			return
		}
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
		if res["call_invite"] == nil {
			errMsg := "failed to initiate call"
			if sErr, ok := res["call_error"].(string); ok && sErr != "" {
				errMsg = sErr
			}
			reply = fmt.Sprintf("Call generate nahi ho paayi (%s) — kripya dobara try karein.", errMsg)
			aiMsg := s.persistAIReply(r, in.PrivateSession, owner, threadID, reqID, "friday-proactive", reply)
			writeJSON(w, http.StatusOK, map[string]any{
				"request_id": reqID, "action_type": "chat", "intent_summary": "proactive_call_failed",
				"reply_text": reply, "model": "friday-proactive", "role": role, "browser_active": false,
				"error": errMsg, "user_message": userMsg, "ai_message": aiMsg,
			})
			return
		}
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
		created, req, err := s.plan(r.Context(), owner, role, scopes, "chat-task-"+reqID, threadID, in.Project, decided.Route, prompt, decided.TargetURL, in.PrivateSession)
		if err == errScope {
			writeJSON(w, 200, map[string]any{"action_type": "restricted", "reply_text": err.Error(), "browser_active": false})
			return
		}
		if err != nil {
			s.writeTaskErr(w, err)
			return
		}
		op, targetURL, actionType := req.Operation, req.URL, "browser_task"
		if req.UseBrave {
			actionType = "desktop_vision"
		}
		statusLine := fmt.Sprintf("%s · %s · %s", req.Target, created.State, created.TaskID)
		if created.Reason != "" {
			statusLine += " · " + created.Reason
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

	if s.router == nil && discussionOnly(prompt) {
		writeJSON(w, 200, map[string]any{"action_type": "chat", "browser_active": false, "reply_text": "Koi action nahi liya. Chat model abhi unavailable hai."})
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
	// Inject Cognee knowledge graph, behavioral user dossier, past voice calls, relay outcomes, & SQLite memory strictly scoped by role!
	if !in.PrivateSession {
		humanItems := s.BuildHumanContextForUser(r.Context(), owner, role, prompt)
		maxHuman := len(humanItems)
		if maxHuman > 12 {
			maxHuman = 12
		}
		raw.ContextItems = append(raw.ContextItems, humanItems[:maxHuman]...)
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

	// Persist visual attachment digest, Cognee graph facts, and behavioral analysis per-user (Admin + Dev Kumar + Akshay) when not Private Session.
	if !in.PrivateSession && res.ErrorCode == "" && strings.TrimSpace(res.VisibleText) != "" {
		if len(in.Attachments) > 0 {
			attSummary := firstAttachmentName
			if attSummary == "" {
				attSummary = "attachment"
			}
			replyDigest := strings.TrimSpace(res.VisibleText)
			if len(replyDigest) > 420 {
				replyDigest = replyDigest[:420] + "..."
			}
			factText := "Shared file/image '" + attSummary + "' in chat (" + prompt + "): " + replyDigest
			_, _ = s.memory.Write(r.Context(), memory.WriteInput{
				Owner:       owner,
				RecordType:  memory.TypeEpisode,
				Project:     "chat:" + threadID,
				Sensitivity: policy.DataShared,
				ContentText: factText,
				SourceRef:   "chat:" + threadID,
			})
			go s.analyzeAndPersistBehaviorAndCognee(context.Background(), owner, role, "File & Chat ("+attSummary+")", "User: "+prompt+"\nFile/Image: "+attSummary+"\nFRIDAY Summary: "+replyDigest)
		} else {
			if s.isLiveModelMode() && len(prompt) >= 18 {
				s.extractAndSaveMemoryAsync(owner, threadID, prompt, res.VisibleText)
			}
			go s.analyzeAndPersistBehaviorAndCognee(context.Background(), owner, role, "Chat", "User ("+s.displayNameForOwner(owner)+"): "+prompt+"\nFRIDAY: "+res.VisibleText)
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
	if discussionOnly(prompt) {
		return intentDecision{Route: "chat", Goal: prompt}
	}
	if strings.TrimSpace(prompt) == "__interactive__" {
		return intentDecision{Route: "browser", Goal: "__interactive__", TargetURL: "https://duckduckgo.com"}
	}
	if hasAttachment || strings.EqualFold(explicitPurpose, "chat_only") {
		return intentDecision{Route: "chat", Goal: prompt}
	}
	urlMatch := urlExtractor.FindString(prompt)
	lower := strings.ToLower(prompt)
	if layoutRequest.MatchString(prompt) && (urlMatch != "" || projectHome(prompt) != "") && containsAny(lower, "check", "measure", "test", "inspect") {
		return intentDecision{Route: "browser", Goal: prompt, TargetURL: urlMatch}
	}
	if strings.EqualFold(explicitPurpose, "desktop_task") {
		return intentDecision{Route: "desktop", Goal: prompt, TargetURL: urlMatch}
	}
	if strings.EqualFold(explicitPurpose, "browser_task") {
		return intentDecision{Route: "browser", Goal: prompt, TargetURL: urlMatch}
	}
	if directWebQuery.MatchString(prompt) {
		return intentDecision{Route: "browser", Goal: prompt, TargetURL: urlMatch}
	}
	if directPCLaunch.MatchString(prompt) {
		return intentDecision{Route: "desktop", Goal: prompt}
	}
	forceTask := strings.EqualFold(explicitPurpose, "task_dispatch")

	// Check cross-user human relay call cues FIRST (e.g. "dev ko call karke pucho...", "teammates se pucho...", "ajay se pucho...")
	callerRole := "teammate"
	if isAdmin {
		callerRole = "admin"
	}
	relayTargets := s.ResolveRelayTargets(owner, callerRole, prompt)
	if !forceTask && len(relayTargets) > 0 && isRelayQuestionCue(lower) {
		return intentDecision{Route: "relay_call", Goal: prompt}
	}

	// Fast proactive call cue (self or teammate call request)
	pastCallAsk := containsAny(lower, "kal ", "yesterday", "kya baat hui", "pichli baar", "last call")
	if !forceTask && !pastCallAsk && (containsAny(lower,
		"call me right now", "call me now", "mujhe call", "teammate ko call", "teammates ko call",
		"devkumar ko call", "dev kumar ko call", "dev ko call", "akshay ko call", "akshaypratap ko call",
		"call dev", "call akshay", "call ajay", "ajay ko call", "phone me now", "mobile par call",
		"phone par call", "call my mobile", "call my phone", "call on my mobile", "call on my phone",
		"ring my phone", "phone karo", "phone lagao", "call lagao", "call kardo", "call krdo",
		"call kar do", "call kr do", "ring karo", "baat karao", "baat karwao",
	) || (len(relayTargets) > 0 && containsAny(lower, "call", "ring", "phone", "dial "))) {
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
		if isAdmin && ((forceTask && desktopHint) || (actionVerb && desktopHint)) {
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
		`- "relay_call": User explicitly wants FRIDAY to place a LIVE phone call right now to ask another person (Dev Kumar, Akshay, all teammates, or Ajay) a question or collect feedback/rating and report back. NEVER use this for questions asking about PAST calls or past feedback (e.g. 'kal dev se kya baat hui thi?' MUST use 'chat').` + "\n" +
		`- "desktop": User wants FRIDAY to control their laptop/PC screen, open or operate Linux apps (Brave, Chrome, YouTube on PC, Files, Terminal, VS Code, Calculator, system UI, cursor, keyboard, folders, notifications on PC), or do ANY task on their computer/laptop.` + "\n" +
		`- "browser": User wants an isolated Cloud Browser task (browsing websites, searching the web in cloud browser, filling web forms in cloud browser) when laptop/PC desktop isn't requested.` + "\n" +
		`- "proactive_call": User explicitly wants FRIDAY to ring/call their phone right now.` + "\n" +
		`- "chat": Normal conversation, Q&A, memory recall about past calls/conversations, coding help, formula, explaining an image/file, or follow-up questions in chat.` + "\n" +
		`Note: Manual Tasks tab requests always prefer "desktop" unless specifically requesting cloud browser.` + "\n" +
		`Return JSON: {"route":"chat|browser|desktop|proactive_call|relay_call","goal":"clean imperative goal","target_url":"optional https://... if explicitly mentioned"}` + "\n" +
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

func isRelayQuestionCue(lower string) bool {
	return containsAny(lower,
		"se pucho", "se pooch", "se poocho", "se puchna", "se puch",
		"ko pucho", "ko pooch", "ko call", "se call", "call karke", "call krke",
		"ask dev", "ask akshay", "ask ajay", "ask sir", "ask teammate", "ask teammates",
		"call dev", "call akshay", "call ajay", "call teammate", "call teammates",
		"puch ke batao", "puchke batao", "puch kar batao", "pooch ke batao",
		"rating lo", "rating lena", "rating leke", "feedback lo", "feedback lena",
	)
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
