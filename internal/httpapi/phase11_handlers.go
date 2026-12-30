package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/ajay/friday/internal/alerts"
	"github.com/ajay/friday/internal/calls"
)

func (s *Server) handleGetAlertPreferences(w http.ResponseWriter, r *http.Request, owner, _ string) {
	prefs, err := s.alerts.GetPreferences(r.Context(), owner)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "ALERTS_ERROR", "failed to read alert preferences")
		return
	}
	writeJSON(w, http.StatusOK, prefs)
}

func (s *Server) handleSetAlertPreferences(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var in alerts.AlertPreferences
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	out, err := s.alerts.SetPreferences(r.Context(), in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_PREFERENCES", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleListIncidents(w http.ResponseWriter, r *http.Request, owner, _ string) {
	items, err := s.alerts.ListIncidents(r.Context(), owner)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "ALERTS_ERROR", "failed to list incidents")
		return
	}
	if items == nil {
		items = []alerts.IncidentRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"incidents": items})
}

func (s *Server) handleIngestSignal(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var in alerts.SignalInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	out, err := s.alerts.IngestSignal(r.Context(), in)
	if err != nil {
		if errors.Is(err, alerts.ErrInvalidSignal) {
			writeErr(w, http.StatusBadRequest, "INVALID_SIGNAL", err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, "ALERTS_ERROR", "signal ingestion failed")
		return
	}

	var invite *calls.CallRecord
	if out.ShouldStartCall {
		rec, err := s.calls.CreateInvite(r.Context(), calls.CreateInviteInput{
			Owner:      owner,
			IncidentID: out.Incident.IncidentID,
			Reason:     out.Incident.Summary,
		})
		if err == nil {
			invite = &rec
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"outcome":     out,
		"call_invite": invite,
	})
}

func (s *Server) handleListCalls(w http.ResponseWriter, r *http.Request, owner, _ string) {
	items, err := s.calls.ListCalls(r.Context(), owner)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "CALLS_ERROR", "failed to list calls")
		return
	}
	if items == nil {
		items = []calls.CallRecord{}
	}
	for i := range items {
		items[i].MediaTicket = ""
	}
	writeJSON(w, http.StatusOK, map[string]any{"calls": items})
}

func (s *Server) handleCreateCallInvite(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var body struct {
		IncidentID     string `json:"incident_id,omitempty"`
		Reason         string `json:"reason"`
		RequestedMedia string `json:"media,omitempty"`
		TTLSeconds     int64  `json:"ttl_seconds,omitempty"`
		VerifiedFacts  string `json:"verified_facts,omitempty"`
		NextAction     string `json:"next_action,omitempty"`
		TargetOwner    string `json:"target_owner,omitempty"`
		TargetUsername string `json:"target_username,omitempty"`
	}
	if !decodeBoundedJSON(w, r, &body) {
		return
	}
	dstOwner := owner
	if strings.TrimSpace(body.TargetOwner) != "" {
		dstOwner = strings.TrimSpace(body.TargetOwner)
	} else if strings.TrimSpace(body.TargetUsername) != "" {
		dstOwner, _ = s.resolveCallRecipient(owner, "admin", body.TargetUsername)
	}
	rec, err := s.calls.CreateInvite(r.Context(), calls.CreateInviteInput{
		Owner:          dstOwner,
		IncidentID:     body.IncidentID,
		Reason:         body.Reason,
		RequestedMedia: body.RequestedMedia,
		TTLSeconds:     body.TTLSeconds,
		VerifiedFacts:  body.VerifiedFacts,
		NextAction:     body.NextAction,
	})
	if err != nil {
		s.writeCallErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleAcceptCall(w http.ResponseWriter, r *http.Request, owner, device, role string) {
	if !s.resolveCallerScopes(r, owner, device, role).CanCall {
		writeErr(w, 403, "CALL_SCOPE", "Calls disabled")
		return
	}
	callID := r.PathValue("id")
	var in calls.AcceptCallInput
	if r.ContentLength > 0 {
		if !decodeBoundedJSON(w, r, &in) {
			return
		}
	}
	in.Owner = owner
	in.CallID = callID
	if strings.TrimSpace(in.DeviceID) == "" {
		in.DeviceID = device
	}
	rec, err := s.calls.AcceptCall(r.Context(), in)
	if err != nil {
		s.writeCallErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleDeclineCall(w http.ResponseWriter, r *http.Request, owner, _ string) {
	callID := r.PathValue("id")
	var body struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength > 0 {
		if !decodeBoundedJSON(w, r, &body) {
			return
		}
	}
	reason := strings.TrimSpace(body.Reason)
	if reason == "" {
		reason = "owner_declined"
	}
	rec, err := s.calls.DeclineOrExpire(r.Context(), owner, callID, reason)
	if err != nil {
		s.writeCallErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleEndCall(w http.ResponseWriter, r *http.Request, owner, _ string) {
	callID := r.PathValue("id")
	var body struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength > 0 {
		if !decodeBoundedJSON(w, r, &body) {
			return
		}
	}
	rec, err := s.calls.EndCall(r.Context(), owner, callID, body.Reason)
	if err != nil {
		s.writeCallErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) writeCallErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, calls.ErrInviteNotFound):
		writeErr(w, http.StatusNotFound, "CALL_NOT_FOUND", err.Error())
	case errors.Is(err, calls.ErrInviteExpired):
		writeErr(w, http.StatusGone, "INVITE_EXPIRED", err.Error())
	case errors.Is(err, calls.ErrAlreadyClaimed), errors.Is(err, calls.ErrCallEnded):
		writeErr(w, http.StatusConflict, "CALL_ALREADY_CLAIMED", err.Error())
	default:
		writeErr(w, http.StatusBadRequest, "INVALID_CALL", err.Error())
	}
}
