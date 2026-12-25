package httpapi

import (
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
	ThreadID    string                    `json:"thread_id"`
	ThreadTitle string                    `json:"thread_title"`
	ClientID    string                    `json:"client_id"`
	RequestID   string                    `json:"request_id"`
	Prompt      string                    `json:"prompt"`
	Purpose     string                    `json:"purpose"`
	Attachments []policy.InlineAttachment `json:"attachments,omitempty"`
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

	var userMsg *chat.MessageRecord
	if strings.TrimSpace(in.ClientID) != "" {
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

	actionKind, targetURL := classifyChatIntent(prompt, in.Purpose, len(in.Attachments) > 0)
	isAdmin := role == "admin"

	// Role-based access boundary for desktop/private owner requests
	if !isAdmin && isRestrictedPrivateOrHostPrompt(prompt) {
		reply := "This action requires Ajay's Admin permissions. As an approved teammate, you can chat with me, attach files for help, start a voice call, or ask me to run public browser searches."
		aiMsg := s.persistAIReply(r, owner, threadID, reqID, "policy", reply)
		writeJSON(w, http.StatusOK, map[string]any{
			"request_id":     reqID,
			"action_type":    "restricted",
			"intent_summary": "Admin permission required",
			"reply_text":     reply,
			"model":          "policy-guard",
			"role":           "chat",
			"browser_active": false,
			"user_message":   userMsg,
			"ai_message":     aiMsg,
		})
		return
	}

	if actionKind == "desktop_brave" || actionKind == "browser_task" {
		op := "browser.agent"
		target := "cloud-worker-01"
		useBrave := false
		if actionKind == "desktop_brave" && isAdmin {
			op = "desktop.brave_youtube"
			target = "desktop-linux"
			useBrave = true
		} else if !isAdmin {
			op = "browser.search"
			target = "cloud-worker-01"
		}

		payloadJSON, _ := json.Marshal(map[string]any{
			"prompt":    prompt,
			"url":       targetURL,
			"use_brave": useBrave,
			"role":      role,
		})
		created, err := s.tasks.CreateTask(r.Context(), tasks.CreateTaskInput{
			Owner:         owner,
			RequestKey:    "chat-task-" + reqID,
			Operation:     op,
			Target:        target,
			Project:       "live-agent",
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
				Prompt:    prompt,
				URL:       targetURL,
				UseBrave:  useBrave,
			})
		}

		statusLine := "Browser task started (`" + created.TaskID + "`). Opening live browser view..."
		if useBrave {
			statusLine = "## Live Desktop & Brave Task Started (`" + created.TaskID + "`)\nI am opening Brave on your Linux desktop now and executing your request with live screen updates."
		} else {
			statusLine = "## Live Browser Task Started (`" + created.TaskID + "`)\nRunning isolated browser automation. Watch live progress in the card below."
		}
		aiMsg := s.persistAIReply(r, owner, threadID, reqID, op, statusLine)
		writeJSON(w, http.StatusOK, map[string]any{
			"request_id":     reqID,
			"action_type":    actionKind,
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

	// Default conversational / analytical / coding / file / formula inference via fixed-role Router
	if s.router == nil {
		writeErr(w, http.StatusServiceUnavailable, "ROUTER_NOT_CONFIGURED", "model router is disabled")
		return
	}

	purpose := policy.PurposeSimpleQA
	modality := policy.ModalityText
	if len(in.Attachments) > 0 {
		for _, a := range in.Attachments {
			if a.Base64Data != "" && !strings.HasPrefix(strings.ToLower(a.MimeType), "text/") {
				modality = policy.ModalityMultimodal
				purpose = policy.PurposeMultimodal
				break
			}
		}
	}
	if strings.Contains(strings.ToLower(prompt), "code") || strings.Contains(strings.ToLower(prompt), "plan") {
		if isAdmin && modality == policy.ModalityText {
			purpose = policy.PurposeComplexPlan
		}
	}
	if !isAdmin {
		purpose = policy.PurposeSimpleQA
		modality = policy.ModalityText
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
	if isAdmin {
		if memRes, err := s.memory.Search(r.Context(), memory.QueryInput{Owner: owner, Query: prompt}); err == nil && len(memRes.Hits) > 0 {
			max := len(memRes.Hits)
			if max > 3 {
				max = 3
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
	aiMsg := s.persistAIReply(r, owner, threadID, reqID, tag, res.VisibleText)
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

func (s *Server) persistAIReply(r *http.Request, owner, threadID, reqID, modelTag, text string) *chat.MessageRecord {
	if strings.TrimSpace(text) == "" {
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

func classifyChatIntent(prompt, explicitPurpose string, hasAttachment bool) (actionKind, url string) {
	if hasAttachment || strings.EqualFold(explicitPurpose, "chat_only") {
		return "chat", ""
	}
	lower := strings.ToLower(prompt)
	if match := urlExtractor.FindString(prompt); match != "" {
		url = match
	}

	// Only classify as browser/desktop action when there is an unmistakable action verb + web/browser/desktop target.
	actionVerb := containsAny(lower, "open ", "launch ", "play ", "watch ", "search youtube", "on youtube", "in brave", "open brave", "browse ", "visit ", "go to ", "kholo", "chalao", "search karo", "youtube pe", "youtube par", "trailer play", "layout check")
	desktopHint := containsAny(lower, "brave", "my laptop", "desktop", "screen", "cursor", "keyboard", "laptop me", "pc me", "system me")
	youtubeOrWebHint := url != "" || containsAny(lower, "youtube", "website", "browser", "marvel", "trailer", "google.com", "github.com")

	if actionVerb && desktopHint {
		if url == "" && strings.Contains(lower, "youtube") {
			url = "https://www.youtube.com"
		}
		return "desktop_brave", url
	}
	if actionVerb && youtubeOrWebHint {
		if url == "" && strings.Contains(lower, "youtube") {
			url = "https://www.youtube.com"
		}
		return "browser_task", url
	}
	return "chat", ""
}

func isRestrictedPrivateOrHostPrompt(prompt string) bool {
	lower := strings.ToLower(prompt)
	return containsAny(lower,
		"my laptop", "ajay's laptop", "ajay laptop", "his desktop", "other devices",
		"connected devices", "show devices", "device data", "contacts of ajay",
		"ajay's memory", "private notes", "open brave on laptop", "brave on ajay",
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
