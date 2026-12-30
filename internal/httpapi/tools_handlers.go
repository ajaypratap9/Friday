package httpapi

import (
	"errors"
	"net/http"

	"github.com/ajay/friday/internal/tools"
)

func (s *Server) handleListTools(w http.ResponseWriter, r *http.Request, owner, _ string) {
	items, err := s.tools.ListTools(r.Context(), owner)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "TOOL_LIST_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tools": items})
}

func (s *Server) handleProposeTool(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var req tools.ProposeToolInput
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	req.Owner = owner
	rec, err := s.tools.ProposeTool(r.Context(), req)
	if err != nil {
		s.writeToolErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleApproveTool(w http.ResponseWriter, r *http.Request, owner, _ string) {
	toolID := r.PathValue("id")
	var req struct {
		ReviewDigest string `json:"review_digest"`
	}
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	rec, err := s.tools.ApproveTool(r.Context(), owner, toolID, req.ReviewDigest)
	if err != nil {
		s.writeToolErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleAuthorizeTool(w http.ResponseWriter, r *http.Request, owner, _ string) {
	toolID := r.PathValue("id")
	var req struct {
		TargetPath  string `json:"target_path"`
		HostInstall bool   `json:"host_install"`
	}
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	rec, err := s.tools.AuthorizeExecution(r.Context(), owner, toolID, req.TargetPath, req.HostInstall)
	if err != nil {
		s.writeToolErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleRevokeTool(w http.ResponseWriter, r *http.Request, owner, _ string) {
	toolID := r.PathValue("id")
	rec, err := s.tools.RevokeTool(r.Context(), owner, toolID)
	if err != nil {
		s.writeToolErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) writeToolErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tools.ErrToolNotFound):
		writeErr(w, http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, tools.ErrDigestMismatch):
		writeErr(w, http.StatusConflict, "TOOL_DIGEST_MISMATCH", err.Error())
	case errors.Is(err, tools.ErrWebConsentForbidden),
		errors.Is(err, tools.ErrHostApprovalRequired),
		errors.Is(err, tools.ErrDirectoryOutOfBounds):
		writeErr(w, http.StatusForbidden, "TOOL_AUTHORIZATION_DENIED", err.Error())
	default:
		writeErr(w, http.StatusBadRequest, "INVALID_TOOL_REQUEST", err.Error())
	}
}

func (s *Server) handleProposeEvidence(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var req tools.EvidenceSkill
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	rec, err := s.tools.ProposeEvidence(r.Context(), owner, req)
	if err != nil {
		s.writeToolErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}
