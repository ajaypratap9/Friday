package httpapi

import (
	"errors"
	"net/http"

	"github.com/ajay/friday/internal/alerts"
	"github.com/ajay/friday/internal/recipes"
)

func (s *Server) handleStartTeachSession(w http.ResponseWriter, r *http.Request, owner, _ string) {
	sess, err := s.recipes.StartTeachSession(r.Context(), owner)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "TEACH_START_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) handleRecordTeachEvent(w http.ResponseWriter, r *http.Request, owner, _ string) {
	sessionID := r.PathValue("id")
	var ev recipes.DemoEvent
	if !decodeBoundedJSON(w, r, &ev) {
		return
	}
	sess, paused, err := s.recipes.RecordDemoEvent(r.Context(), owner, sessionID, ev)
	if err != nil {
		s.writeRecipeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": sess, "paused_sensitive": paused})
}

func (s *Server) handleCompileTeachSession(w http.ResponseWriter, r *http.Request, owner, _ string) {
	sessionID := r.PathValue("id")
	var req struct {
		Name             string `json:"name"`
		AllowedOutputDir string `json:"allowed_output_dir"`
		DestinationURI   string `json:"destination_uri"`
	}
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	rec, err := s.recipes.StopAndCompile(r.Context(), owner, sessionID, req.Name, req.AllowedOutputDir, req.DestinationURI)
	if err != nil {
		s.writeRecipeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleListRecipes(w http.ResponseWriter, r *http.Request, owner, _ string) {
	items, err := s.recipes.ListRecipes(r.Context(), owner)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "RECIPE_LIST_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recipes": items})
}

func (s *Server) handleCompileAxeRecipe(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var req recipes.AxeAnimationInput
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	req.Owner = owner
	rec, err := s.recipes.CompileAxeAnimationRecipe(r.Context(), req)
	if err != nil {
		s.writeRecipeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleReviewRecipe(w http.ResponseWriter, r *http.Request, owner, _ string) {
	id := r.PathValue("id")
	var req struct {
		ReviewDigest string `json:"review_digest"`
	}
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	rec, err := s.recipes.ReviewAndApproveRecipe(r.Context(), owner, id, req.ReviewDigest)
	if err != nil {
		s.writeRecipeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleDryRunRecipe(w http.ResponseWriter, r *http.Request, owner, _ string) {
	id := r.PathValue("id")
	var req recipes.DryRunInput
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	res, err := s.recipes.DryRun(r.Context(), owner, id, req)
	if err != nil {
		s.writeRecipeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleScheduleRecipe(w http.ResponseWriter, r *http.Request, owner, _ string) {
	id := r.PathValue("id")
	var req struct {
		Version int `json:"version"`
	}
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	rec, err := s.recipes.ScheduleRecipe(r.Context(), owner, id, req.Version)
	if err != nil {
		s.writeRecipeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleExecuteRecipe(w http.ResponseWriter, r *http.Request, owner, _ string) {
	id := r.PathValue("id")
	var req recipes.ExecuteRecipeInput
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	req.RecipeID = id
	res, err := s.recipes.ExecuteRecipe(r.Context(), owner, req)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error_code": "RECIPE_EXECUTION_PAUSED",
			"message":    err.Error(),
			"outcome":    res,
		})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDisableRecipe(w http.ResponseWriter, r *http.Request, owner, _ string) {
	rec, err := s.recipes.DisableSchedule(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		s.writeRecipeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleDeleteRecipe(w http.ResponseWriter, r *http.Request, owner, _ string) {
	if err := s.recipes.DeleteRecipe(r.Context(), owner, r.PathValue("id")); err != nil {
		s.writeRecipeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleDeliverDigest(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var req alerts.DigestRequest
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	req.Owner = owner
	rec, err := s.alerts.GenerateAndDeliverDigest(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "DIGEST_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleListDigests(w http.ResponseWriter, r *http.Request, owner, _ string) {
	items, err := s.alerts.ListDigests(r.Context(), owner)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "DIGEST_LIST_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"digests": items})
}

func (s *Server) handleMuteDigests(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var req struct {
		Muted  bool `json:"muted"`
		Budget int  `json:"daily_interrupt_budget"`
	}
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	prefs, err := s.alerts.SetDigestMute(r.Context(), owner, req.Muted, req.Budget)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "DIGEST_MUTE_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, prefs)
}

func (s *Server) handleSnoozeDigests(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var req struct {
		SnoozeDurationMS int64 `json:"snooze_duration_ms"`
	}
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	prefs, err := s.alerts.SnoozeDigests(r.Context(), owner, req.SnoozeDurationMS)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "DIGEST_SNOOZE_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, prefs)
}

func (s *Server) writeRecipeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, recipes.ErrSessionNotFound), errors.Is(err, recipes.ErrRecipeNotFound):
		writeErr(w, http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, recipes.ErrFreshReviewRequired), errors.Is(err, recipes.ErrDestinationChanged),
		errors.Is(err, recipes.ErrLayoutLocatorChanged), errors.Is(err, recipes.ErrDuplicateScheduleRun):
		writeErr(w, http.StatusConflict, "RECIPE_REVIEW_OR_DRIFT_CONFLICT", err.Error())
	case errors.Is(err, recipes.ErrPublishRequiresGrant):
		writeErr(w, http.StatusForbidden, "PUBLISH_GRANT_REQUIRED", err.Error())
	default:
		writeErr(w, http.StatusBadRequest, "INVALID_RECIPE_REQUEST", err.Error())
	}
}

func (s *Server) handleCompileEvidence(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var req recipes.EvidenceInput
	if !decodeBoundedJSON(w, r, &req) {
		return
	}
	rec, err := s.recipes.CompileEvidence(r.Context(), owner, req)
	if err != nil {
		s.writeToolErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}
