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
	permissions := map[string]UserScopes{}
	for _, acc := range s.accounts {
		if acc.Owner != "" && !seenOwners[acc.Owner] {
			seenOwners[acc.Owner] = true
			owners = append(owners, acc.Owner)
			permissions[acc.Owner] = s.resolveUserScopes(ctx, acc.Username, acc.Role)
		}
	}
	for _, owner := range owners {
		if !permissions[owner].CanProactiveNotify {
			continue
		}
		delivered, err := s.reminders.ProcessDueReminders(ctx, owner)
		if err != nil {
			continue
		}
		for _, rem := range delivered {
			shouldCall := permissions[owner].CanCall && reminderCall(rem.CallRequested, rem.MessageText, rem.IANAZone, rem.DeliveredUTC)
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
		} else {
			out["call_error"] = err.Error()
		}
	}
	return out
}

func (s *Server) handlePendingCalls(w http.ResponseWriter, r *http.Request, owner, principal string, role string) {
	sc := s.resolveCallerScopes(r, owner, principal, role)
	if !sc.CanCall || !sc.CanProactiveNotify {
		writeErr(w, 403, "CALL_SCOPE", "Invites disabled")
		return
	}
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
	writeJSON(w, http.StatusOK, map[string]any{
		"pending_calls":  offered,
		"server_now_utc": now,
	})
}

func (s *Server) handleProactiveTick(w http.ResponseWriter, r *http.Request, _ string, _ string) {
	s.ProactiveDaemonTick(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ticked": true})
}

// resolveCallRecipient matches an explicit target user (admin or teammate) from natural speech/text
// when called by an Admin, or falls back cleanly to the caller's own owner scope.
func (s *Server) resolveCallRecipient(callerOwner, callerRole, hint string) (targetOwner, targetLabel string) {
	if callerRole == "admin" && strings.TrimSpace(hint) != "" {
		low := strings.ToLower(hint)
		for _, acc := range s.accounts {
			if acc.Owner == "" {
				continue
			}
			u := strings.ToLower(strings.TrimSpace(acc.Username))
			d := strings.ToLower(strings.TrimSpace(acc.DisplayName))
			first := ""
			if fields := strings.Fields(d); len(fields) > 0 && len(fields[0]) >= 3 {
				first = fields[0]
			}
			matched := (u != "" && strings.Contains(low, u)) ||
				(d != "" && strings.Contains(low, d)) ||
				(first != "" && strings.Contains(low, first))
			if matched && acc.Owner != callerOwner {
				lbl := strings.TrimSpace(acc.DisplayName)
				if lbl == "" {
					lbl = acc.Username
				}
				return acc.Owner, lbl
			}
		}
	}
	return callerOwner, ""
}

func (s *Server) handleProactiveTrigger(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var body struct {
		TargetOwner    string `json:"target_owner"`
		TargetUsername string `json:"target_username"`
		ThreadID       string `json:"thread_id"`
		Message        string `json:"message"`
		InitiateCall   bool   `json:"initiate_call"`
		CallReason     string `json:"call_reason"`
	}
	if !decodeBoundedJSON(w, r, &body) {
		return
	}
	dstOwner := strings.TrimSpace(body.TargetOwner)
	if dstOwner == "" && strings.TrimSpace(body.TargetUsername) != "" {
		dstOwner, _ = s.resolveCallRecipient(owner, "admin", body.TargetUsername)
	}
	if dstOwner == "" {
		dstOwner = owner
	}
	res := s.InitiateProactiveOutreach(r.Context(), dstOwner, body.ThreadID, body.Message, body.InitiateCall, body.CallReason)
	writeJSON(w, http.StatusCreated, res)
}

func reminderCall(explicit bool, text, zone string, ms int64) bool {
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "" {
		return false
	}
	hour := time.UnixMilli(ms).In(loc).Hour()
	lower := strings.ToLower(text)
	return hour >= 8 && hour < 22 && explicit && !containsAny(lower, "don't", "do not", "mat ", "nahi", "never")
}
