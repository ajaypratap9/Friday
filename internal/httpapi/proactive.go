package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/calls"
	"github.com/ajay/friday/internal/chat"
)

// StartProactiveLoop runs FRIDAY's autonomous background loop for due reminders,
// proactive user notifications, and self-initiated priority calls.
func (s *Server) StartProactiveLoop(ctx context.Context) {
	go func() {
		tk := time.NewTicker(15 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
				s.ProactiveDaemonTick(ctx)
			}
		}
	}()
}

// ProactiveDaemonTick checks due reminders across registered owners and initiates
// genuine FRIDAY chat messages & calls cleanly.
func (s *Server) ProactiveDaemonTick(ctx context.Context) {
	seenOwners := map[string]bool{}
	var owners []string
	for _, acc := range s.accounts {
		if acc.Owner != "" && !seenOwners[acc.Owner] {
			seenOwners[acc.Owner] = true
			owners = append(owners, acc.Owner)
		}
	}
	for _, owner := range owners {
		delivered, err := s.reminders.ProcessDueReminders(ctx, owner)
		if err != nil {
			continue
		}
		for _, rem := range delivered {
			shouldCall := containsAny(strings.ToLower(rem.MessageText), "call", "urgent", "ring", "priority", "phone")
			_ = s.InitiateProactiveOutreach(ctx, owner, "thread-proactive", rem.MessageText, shouldCall, rem.MessageText)
		}
	}
}

// InitiateProactiveOutreach allows FRIDAY itself to proactively message a user in Chat
// and optionally initiate an incoming Call invite to the user's connected devices.
func (s *Server) InitiateProactiveOutreach(
	ctx context.Context,
	owner, threadID, message string,
	initiateCall bool,
	callReason string,
) map[string]any {
	if strings.TrimSpace(threadID) == "" {
		threadID = "thread-proactive"
	}
	out := map[string]any{"owner": owner, "thread_id": threadID}
	if strings.TrimSpace(message) != "" {
		msg, err := s.chatSvc.PostMessage(ctx, chat.PostMessageInput{
			Owner:        owner,
			SenderDevice: "friday-ai (proactive)",
			ThreadID:     threadID,
			ThreadTitle:  "FRIDAY Proactive",
			ClientID:     "proactive-" + uuid.NewString()[:10],
			Body:         message,
		})
		if err == nil {
			out["message"] = msg
		}
	}
	if initiateCall {
		reason := strings.TrimSpace(callReason)
		if reason == "" {
			reason = message
		}
		if reason == "" {
			reason = "FRIDAY Proactive Call"
		}
		rec, err := s.calls.CreateInvite(ctx, calls.CreateInviteInput{
			Owner:          owner,
			Reason:         reason,
			RequestedMedia: "audio",
			TTLSeconds:     60,
			VerifiedFacts:  message,
			NextAction:     "Answer to talk live with FRIDAY",
		})
		if err == nil {
			out["call_invite"] = rec
		}
	}
	return out
}

func (s *Server) handlePendingCalls(w http.ResponseWriter, r *http.Request, owner, _ string, _ string) {
	items, err := s.calls.ListCalls(r.Context(), owner)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "CALLS_ERROR", "failed to check pending calls")
		return
	}
	now := s.store.Clock().NowUnixMS()
	var offered []calls.CallRecord
	for _, c := range items {
		if c.State == "offered" && c.ExpiresUTC > now {
			offered = append(offered, c)
		}
	}
	if offered == nil {
		offered = []calls.CallRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"pending_calls": offered})
}

func (s *Server) handleProactiveTick(w http.ResponseWriter, r *http.Request, _ string, _ string) {
	s.ProactiveDaemonTick(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ticked": true})
}

func (s *Server) handleProactiveTrigger(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var body struct {
		TargetOwner  string `json:"target_owner"`
		ThreadID     string `json:"thread_id"`
		Message      string `json:"message"`
		InitiateCall bool   `json:"initiate_call"`
		CallReason   string `json:"call_reason"`
	}
	if !decodeBoundedJSON(w, r, &body) {
		return
	}
	dstOwner := strings.TrimSpace(body.TargetOwner)
	if dstOwner == "" {
		dstOwner = owner
	}
	res := s.InitiateProactiveOutreach(r.Context(), dstOwner, body.ThreadID, body.Message, body.InitiateCall, body.CallReason)
	writeJSON(w, http.StatusCreated, res)
}
