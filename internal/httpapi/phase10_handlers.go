package httpapi

import (
	"errors"
	"net/http"

	"github.com/ajay/friday/internal/models"
)

func (s *Server) handleStartLiveSession(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var in models.StartLiveInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	view, err := s.live.StartSession(r.Context(), in)
	if err != nil {
		s.writeLiveErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (s *Server) handleGetLiveSession(w http.ResponseWriter, r *http.Request, owner, _ string) {
	view, err := s.live.GetSession(owner, r.PathValue("id"))
	if err != nil {
		s.writeLiveErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleSubmitLiveTurn(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var in models.LiveTurnInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	in.SessionID = r.PathValue("id")
	res, err := s.live.SubmitTurn(r.Context(), in)
	if err != nil {
		s.writeLiveErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleInterruptLiveSession(w http.ResponseWriter, r *http.Request, owner, _ string) {
	id := r.PathValue("id")
	var body struct {
		Reason string `json:"reason"`
		Target string `json:"target"`
	}
	if r.ContentLength > 0 {
		if !decodeBoundedJSON(w, r, &body) {
			return
		}
	}
	view, err := s.live.InterruptAndPivot(owner, id, body.Reason, body.Target)
	if err != nil {
		s.writeLiveErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleDropLiveSession(w http.ResponseWriter, r *http.Request, owner, _ string) {
	view, err := s.live.SimulateTransportDrop(owner, r.PathValue("id"))
	if err != nil {
		s.writeLiveErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleReconnectLiveSession(w http.ResponseWriter, r *http.Request, owner, _ string) {
	id := r.PathValue("id")
	body := struct {
		MicPermitted bool `json:"mic_permitted"`
	}{MicPermitted: true}
	if r.ContentLength > 0 {
		if !decodeBoundedJSON(w, r, &body) {
			return
		}
	}
	view, err := s.live.ReconnectSession(owner, id, body.MicPermitted)
	if err != nil {
		s.writeLiveErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleEndLiveSession(w http.ResponseWriter, r *http.Request, owner, _ string) {
	view, err := s.live.EndSession(owner, r.PathValue("id"))
	if err != nil {
		s.writeLiveErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) writeLiveErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, models.ErrLiveActivationRequired):
		writeErr(w, http.StatusForbidden, "LIVE_ACTIVATION_REQUIRED", err.Error())
	case errors.Is(err, models.ErrLiveSessionNotFound):
		writeErr(w, http.StatusNotFound, "LIVE_SESSION_NOT_FOUND", err.Error())
	case errors.Is(err, models.ErrLiveClosed):
		writeErr(w, http.StatusConflict, "LIVE_SESSION_CLOSED", err.Error())
	case errors.Is(err, models.ErrStaleTurnGeneration):
		writeErr(w, http.StatusConflict, "STALE_TURN_GENERATION", err.Error())
	case errors.Is(err, models.ErrInvalidEphemeralToken):
		writeErr(w, http.StatusUnauthorized, "INVALID_EPHEMERAL_TOKEN", err.Error())
	default:
		writeErr(w, http.StatusBadRequest, "LIVE_ERROR", err.Error())
	}
}
