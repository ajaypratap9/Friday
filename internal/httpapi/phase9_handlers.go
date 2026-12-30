package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ajay/friday/internal/artifacts"
	"github.com/ajay/friday/internal/tasks"
)

// SetArtifactsDir overrides the blob directory used for verified off-DB artifacts and OTA updates.
func (s *Server) SetArtifactsDir(dir string) {
	if strings.TrimSpace(dir) != "" {
		cleanDir := filepath.Clean(dir)
		s.artifacts = artifacts.NewService(s.store, cleanDir)
		if s.updates != nil {
			s.updates.setDir(filepath.Join(filepath.Dir(cleanDir), "updates"))
		}
	}
}

func (s *Server) hasOnlineCloudWorker(ctx context.Context, owner, target string) bool {
	devs, err := s.devices.ListDevices(ctx, owner)
	if err != nil {
		return false
	}
	for _, d := range devs {
		if d.DeviceID == target || (target == "cloud-worker" && strings.HasPrefix(d.DeviceID, "cloud-worker")) {
			if d.PresenceStatus == "connected" && (d.Mode == "remote_ready" || d.Mode == "active") {
				return true
			}
		}
	}
	return false
}

func (s *Server) hasOnlineDesktop(ctx context.Context, owner string) bool {
	devs, err := s.devices.ListWorkspaceDevices(ctx, owner)
	if err != nil {
		return false
	}
	for _, d := range devs {
		if d.DeviceID == "desktop-linux" || strings.EqualFold(d.Platform, "linux") {
			if d.PresenceStatus == "connected" && (d.Mode == "remote_ready" || d.Mode == "active") {
				return true
			}
		}
	}
	return false
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request, owner, _ string) {
	limit := 25
	if raw := r.URL.Query().Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 || v > 100 {
			writeErr(w, http.StatusBadRequest, "INVALID_LIMIT", "limit must be between 1 and 100")
			return
		}
		limit = v
	}
	items, err := s.tasks.ListWorkspaceTasks(r.Context(), owner, true, limit)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": items})
}

func (s *Server) handleCreateArtifact(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var in artifacts.CreateArtifactInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	rec, err := s.artifacts.CreateArtifact(r.Context(), in)
	if err != nil {
		s.writeArtifactErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleListArtifacts(w http.ResponseWriter, r *http.Request, owner, _ string) {
	taskID := strings.TrimSpace(r.URL.Query().Get("task_id"))
	recs, err := s.artifacts.ListArtifacts(r.Context(), owner, taskID)
	if err != nil {
		s.writeArtifactErr(w, err)
		return
	}
	if recs == nil {
		recs = []artifacts.ArtifactRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"artifacts": recs})
}

func (s *Server) handleCompleteArtifact(w http.ResponseWriter, r *http.Request, owner, _ string) {
	artifactID := r.PathValue("id")
	var expectedSHA, summaryJSON string
	var payload []byte

	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "application/json") {
		r.Body = http.MaxBytesReader(w, r.Body, artifacts.MaxArtifactBytes+64*1024)
		var body struct {
			SHA256        string `json:"sha256"`
			SummaryJSON   string `json:"summary_json"`
			ContentBase64 string `json:"content_base64"`
			ContentText   string `json:"content_text"`
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "BAD_JSON", "malformed artifact completion payload")
			return
		}
		expectedSHA = body.SHA256
		summaryJSON = body.SummaryJSON
		if body.ContentBase64 != "" {
			raw, err := base64.StdEncoding.DecodeString(body.ContentBase64)
			if err != nil {
				writeErr(w, http.StatusBadRequest, "BAD_BASE64", "invalid content_base64")
				return
			}
			payload = raw
		} else {
			payload = []byte(body.ContentText)
		}
	} else {
		raw, err := io.ReadAll(io.LimitReader(r.Body, artifacts.MaxArtifactBytes+1))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "READ_ERROR", "failed reading artifact payload")
			return
		}
		if int64(len(raw)) > artifacts.MaxArtifactBytes {
			writeErr(w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "artifact exceeds bounded transfer size")
			return
		}
		payload = raw
		expectedSHA = r.Header.Get("X-Artifact-SHA256")
		summaryJSON = r.Header.Get("X-Artifact-Summary")
	}

	rec, err := s.artifacts.CompleteArtifact(r.Context(), owner, artifactID, expectedSHA, summaryJSON, payload)
	if err != nil {
		s.writeArtifactErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleGetArtifactContent(w http.ResponseWriter, r *http.Request, owner, _ string) {
	artifactID := r.PathValue("id")
	rec, raw, err := s.artifacts.ReadArtifactContent(r.Context(), owner, artifactID)
	if err != nil {
		s.writeArtifactErr(w, err)
		return
	}
	w.Header().Set("Content-Type", rec.MimeType)
	if rec.SHA256 != "" {
		w.Header().Set("ETag", `"`+rec.SHA256+`"`)
		w.Header().Set("X-Artifact-SHA256", rec.SHA256)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) resolveTakeoverTaskOwner(w http.ResponseWriter, r *http.Request, owner, role, taskID string) (string, bool) {
	scopes := s.resolveCallerScopes(r, owner, "", role)
	if role != "admin" && !scopes.CanTakeover {
		writeErr(w, http.StatusForbidden, "TAKEOVER_FORBIDDEN", "browser takeover disabled for this account")
		return "", false
	}
	taskOwner, err := s.tasks.ResolveTaskOwnerForWorkspace(r.Context(), owner, role == "admin", taskID)
	if err != nil {
		if role != "admin" && errors.Is(err, tasks.ErrTaskNotFound) {
			writeErr(w, http.StatusForbidden, "TAKEOVER_FORBIDDEN", "cannot access another user's browser task")
			return "", false
		}
		s.writeTaskErr(w, err)
		return "", false
	}
	return taskOwner, true
}

func (s *Server) handlePauseTakeover(w http.ResponseWriter, r *http.Request, owner, _ string, role string) {
	taskID := r.PathValue("id")
	taskOwner, ok := s.resolveTakeoverTaskOwner(w, r, owner, role, taskID)
	if !ok {
		return
	}
	var body struct {
		OriginURL string `json:"origin_url"`
	}
	if r.ContentLength > 0 {
		if !decodeBoundedJSON(w, r, &body) {
			return
		}
	}
	st, err := s.tasks.PauseForTakeover(r.Context(), taskOwner, taskID, body.OriginURL)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleResumeTakeover(w http.ResponseWriter, r *http.Request, owner, _ string, role string) {
	taskID := r.PathValue("id")
	taskOwner, ok := s.resolveTakeoverTaskOwner(w, r, owner, role, taskID)
	if !ok {
		return
	}
	var body struct {
		OriginURL string `json:"origin_url"`
	}
	if r.ContentLength > 0 {
		if !decodeBoundedJSON(w, r, &body) {
			return
		}
	}
	st, err := s.tasks.ResumeFromTakeover(r.Context(), taskOwner, taskID, body.OriginURL)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleStopTakeover(w http.ResponseWriter, r *http.Request, owner, _ string, role string) {
	taskID := r.PathValue("id")
	taskOwner, ok := s.resolveTakeoverTaskOwner(w, r, owner, role, taskID)
	if !ok {
		return
	}
	st, err := s.tasks.StopTakeoverSession(r.Context(), taskOwner, taskID)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleGetTakeover(w http.ResponseWriter, r *http.Request, owner, _ string, role string) {
	taskID := r.PathValue("id")
	taskOwner, ok := s.resolveTakeoverTaskOwner(w, r, owner, role, taskID)
	if !ok {
		return
	}
	st, err := s.tasks.GetTakeoverState(r.Context(), taskOwner, taskID)
	// Ownership was checked above. A fresh desktop task has no takeover row yet.
	if errors.Is(err, tasks.ErrTaskNotFound) && r.URL.Query().Get("initial") == "1" {
		writeJSON(w, http.StatusOK, tasks.BrowserTakeoverState{TaskID: taskID, State: "automated"})
		return
	}
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) writeArtifactErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, artifacts.ErrLocalOnlyDenied):
		writeErr(w, http.StatusForbidden, "LOCAL_ONLY_DENIED", err.Error())
	case errors.Is(err, artifacts.ErrArtifactNotFound):
		writeErr(w, http.StatusNotFound, "ARTIFACT_NOT_FOUND", err.Error())
	case errors.Is(err, artifacts.ErrDigestMismatch):
		writeErr(w, http.StatusUnprocessableEntity, "ARTIFACT_DIGEST_MISMATCH", err.Error())
	case errors.Is(err, artifacts.ErrInvalidArtifact):
		writeErr(w, http.StatusBadRequest, "INVALID_ARTIFACT", err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, "ARTIFACT_ERROR", "artifact operation failed")
	}
}
