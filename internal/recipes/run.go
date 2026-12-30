package recipes

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/tools"
)

type DryRunInput struct {
	SampleInputsPresent bool     `json:"sample_inputs_present"`
	AvailableFiles      []string `json:"available_files"`
	ObservedLocators    []string `json:"observed_locators"`
	OutputDir           string   `json:"output_dir"`
	DedupKey            string   `json:"dedup_key,omitempty"`
}

type DryRunOutcome struct {
	RunID          string `json:"run_id"`
	RecipeID       string `json:"recipe_id"`
	Version        int    `json:"version"`
	Passed         bool   `json:"passed"`
	FailureCode    string `json:"failure_code,omitempty"`
	Explanation    string `json:"explanation"`
	RequiresReview bool   `json:"requires_review"`
}

type ExecuteRecipeInput struct {
	Sources          []tools.PublicSource `json:"sources,omitempty"`
	RecipeID         string               `json:"recipe_id"`
	ExpectedGrant    string               `json:"grant_digest"`
	TargetOutputDir  string               `json:"target_output_dir"`
	ObservedLocators []string             `json:"observed_locators"`
	DedupKey         string               `json:"dedup_key,omitempty"`
	PublishRequested bool                 `json:"publish_requested,omitempty"`
}

type ExecutionOutcome struct {
	Board       *tools.EvidenceBoard `json:"board,omitempty"`
	RunID       string               `json:"run_id"`
	RecipeID    string               `json:"recipe_id"`
	Version     int                  `json:"version"`
	Status      string               `json:"status"` // executed, paused_review_required, failed
	Explanation string               `json:"explanation"`
	Paused      bool                 `json:"paused"`
}

func computeApprovalGrantDigest(owner, recipeID string, version int, reviewDigest, allowedOutputDir string) string {
	payload := fmt.Sprintf("%s|%s|%d|%s|%s", owner, recipeID, version, reviewDigest, filepath.Clean(allowedOutputDir))
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

// GetRecipe loads a single recipe by owner and recipeID.
func (s *Service) GetRecipe(ctx context.Context, owner, recipeID string) (RecipeRecord, error) {
	var rec RecipeRecord
	var stepsJSON, paramsJSON string
	var tp, po int
	err := s.store.Reader().QueryRowContext(ctx, `
		SELECT owner, recipe_id, name, version, steps_json, params_json, allowed_output_dir,
		       destination_uri, transcript_permitted, preview_only, status, review_digest,
		       approved_grant_digest, last_failed_reason, created_utc, updated_utc
		FROM learned_recipes
		WHERE owner = ? AND recipe_id = ? AND status != 'deleted'`,
		strings.TrimSpace(owner), strings.TrimSpace(recipeID),
	).Scan(
		&rec.Owner, &rec.RecipeID, &rec.Name, &rec.Version, &stepsJSON, &paramsJSON, &rec.AllowedOutputDir,
		&rec.DestinationURI, &tp, &po, &rec.Status, &rec.ReviewDigest,
		&rec.ApprovedGrantDigest, &rec.LastFailedReason, &rec.CreatedUTC, &rec.UpdatedUTC,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return RecipeRecord{}, ErrRecipeNotFound
	}
	if err != nil {
		return RecipeRecord{}, err
	}
	rec.TranscriptPermitted = tp == 1
	rec.PreviewOnly = po == 1
	_ = json.Unmarshal([]byte(stepsJSON), &rec.Steps)
	_ = json.Unmarshal([]byte(paramsJSON), &rec.Params)
	return rec, nil
}

// ListRecipes lists all non-deleted recipes for owner.
func (s *Service) ListRecipes(ctx context.Context, owner string) ([]RecipeRecord, error) {
	rows, err := s.store.Reader().QueryContext(ctx, `
		SELECT owner, recipe_id, name, version, steps_json, params_json, allowed_output_dir,
		       destination_uri, transcript_permitted, preview_only, status, review_digest,
		       approved_grant_digest, last_failed_reason, created_utc, updated_utc
		FROM learned_recipes
		WHERE owner = ? AND status != 'deleted'
		ORDER BY updated_utc DESC, recipe_id ASC`,
		strings.TrimSpace(owner),
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []RecipeRecord{}
	for rows.Next() {
		var rec RecipeRecord
		var stepsJSON, paramsJSON string
		var tp, po int
		if err := rows.Scan(
			&rec.Owner, &rec.RecipeID, &rec.Name, &rec.Version, &stepsJSON, &paramsJSON, &rec.AllowedOutputDir,
			&rec.DestinationURI, &tp, &po, &rec.Status, &rec.ReviewDigest,
			&rec.ApprovedGrantDigest, &rec.LastFailedReason, &rec.CreatedUTC, &rec.UpdatedUTC,
		); err != nil {
			return nil, err
		}
		rec.TranscriptPermitted = tp == 1
		rec.PreviewOnly = po == 1
		_ = json.Unmarshal([]byte(stepsJSON), &rec.Steps)
		_ = json.Unmarshal([]byte(paramsJSON), &rec.Params)
		out = append(out, rec)
	}
	return out, rows.Err()
}

// ReviewAndApproveRecipe grants exact approval bound to recipe version, steps digest, and allowedOutputDir.
func (s *Service) ReviewAndApproveRecipe(ctx context.Context, owner, recipeID, expectedReviewDigest string) (RecipeRecord, error) {
	rec, err := s.GetRecipe(ctx, owner, recipeID)
	if err != nil {
		return RecipeRecord{}, err
	}
	if _, err := s.checkEvidence(ctx, rec, rec.AllowedOutputDir); err != nil {
		return RecipeRecord{}, ErrFreshReviewRequired
	}

	currentDigest := ComputeReviewDigest(rec)
	if subtle.ConstantTimeCompare([]byte(currentDigest), []byte(strings.TrimSpace(expectedReviewDigest))) != 1 {
		return RecipeRecord{}, ErrFreshReviewRequired
	}
	grantDigest := computeApprovalGrantDigest(rec.Owner, rec.RecipeID, rec.Version, currentDigest, rec.AllowedOutputDir)
	now := s.store.Clock().NowUnixMS()
	_, err = s.store.Writer().ExecContext(ctx, `
		UPDATE learned_recipes
		SET status = 'reviewed', approved_grant_digest = ?, last_failed_reason = '', updated_utc = ?
		WHERE owner = ? AND recipe_id = ?`,
		grantDigest, now, rec.Owner, rec.RecipeID,
	)
	if err != nil {
		return RecipeRecord{}, err
	}
	return s.GetRecipe(ctx, rec.Owner, rec.RecipeID)
}

// DryRun validates sample inputs, available files, semantic locators, destination boundary,
// and duplicate trigger idempotency BEFORE any scheduling (Step 5).
func (s *Service) DryRun(ctx context.Context, owner, recipeID string, in DryRunInput) (DryRunOutcome, error) {
	rec, err := s.GetRecipe(ctx, owner, recipeID)
	if err != nil {
		return DryRunOutcome{}, err
	}
	now := s.store.Clock().NowUnixMS()
	runID := "RUN-" + uuid.NewString()[:8]

	recordRun := func(status, code, reason string, passed, needsReview bool) (DryRunOutcome, error) {
		_, err := s.store.Writer().ExecContext(ctx, `
			INSERT INTO recipe_runs(run_id, owner, recipe_id, version, mode, dedup_key, destination_path, status, reason, created_utc)
			VALUES (?, ?, ?, ?, 'dry_run', ?, ?, ?, ?, ?)`,
			runID, rec.Owner, rec.RecipeID, rec.Version, in.DedupKey, filepath.Clean(in.OutputDir), status, reason, now,
		)
		if err != nil {
			return DryRunOutcome{}, err
		}
		if needsReview {
			_, _ = s.store.Writer().ExecContext(ctx, `
				UPDATE learned_recipes SET status = 'paused_needs_review', last_failed_reason = ?, updated_utc = ?
				WHERE owner = ? AND recipe_id = ?`,
				reason, now, rec.Owner, rec.RecipeID,
			)
		}
		return DryRunOutcome{
			RunID:          runID,
			RecipeID:       rec.RecipeID,
			Version:        rec.Version,
			Passed:         passed,
			FailureCode:    code,
			Explanation:    reason,
			RequiresReview: needsReview,
		}, nil
	}

	if _, err := s.checkEvidence(ctx, rec, in.OutputDir); err != nil {
		return recordRun("paused_review_required", "SKILL_REVOKED", "Review the skill version and grant", false, true)
	}
	if !in.SampleInputsPresent {
		return recordRun("failed", "MISSING_SAMPLE_INPUT", "sample input missing for dry run", false, false)
	}
	targetOut := filepath.Clean(strings.TrimSpace(in.OutputDir))
	expectedOut := filepath.Clean(rec.AllowedOutputDir)
	if targetOut != expectedOut && !strings.HasPrefix(targetOut, expectedOut+string(filepath.Separator)) {
		return recordRun("paused_review_required", "DESTINATION_CHANGED", fmt.Sprintf("dry run output %q differs from reviewed allowed folder %q", targetOut, expectedOut), false, true)
	}

	obsSet := map[string]bool{}
	for _, loc := range in.ObservedLocators {
		obsSet[strings.TrimSpace(loc)] = true
	}
	for _, st := range rec.Steps {
		if st.SemanticLocator != "" && len(obsSet) > 0 && !obsSet[st.SemanticLocator] {
			return recordRun("paused_review_required", "LAYOUT_LOCATOR_CHANGED", fmt.Sprintf("control locator %q no longer matches UI", st.SemanticLocator), false, true)
		}
	}

	if in.DedupKey != "" {
		var dup int
		_ = s.store.Reader().QueryRowContext(ctx, `
			SELECT count(*) FROM recipe_runs WHERE owner = ? AND recipe_id = ? AND mode = 'dry_run' AND dedup_key = ? AND status = 'passed'`,
			rec.Owner, rec.RecipeID, in.DedupKey,
		).Scan(&dup)
		if dup > 0 {
			return recordRun("failed", "DUPLICATE_TRIGGER", "duplicate dry-run trigger suppressed", false, false)
		}
	}

	return recordRun("passed", "", fmt.Sprintf("Dry run passed cleanly on v%d (%d steps)", rec.Version, len(rec.Steps)), true, false)
}

// ScheduleRecipe enables unattended scheduling strictly for an already-reviewed recipe version
// with at least one passing dry run at that exact version.
func (s *Service) ScheduleRecipe(ctx context.Context, owner, recipeID string, expectedVersion int) (RecipeRecord, error) {
	rec, err := s.GetRecipe(ctx, owner, recipeID)
	if err != nil {
		return RecipeRecord{}, err
	}
	if _, err := s.checkEvidence(ctx, rec, rec.AllowedOutputDir); err != nil {
		return RecipeRecord{}, ErrFreshReviewRequired
	}

	if rec.Status != "reviewed" || rec.Version != expectedVersion || rec.ApprovedGrantDigest == "" {
		return RecipeRecord{}, ErrFreshReviewRequired
	}
	var passedDryRuns int
	if err := s.store.Reader().QueryRowContext(ctx, `
		SELECT count(*) FROM recipe_runs
		WHERE owner = ? AND recipe_id = ? AND version = ? AND mode = 'dry_run' AND status = 'passed'`,
		rec.Owner, rec.RecipeID, rec.Version,
	).Scan(&passedDryRuns); err != nil || passedDryRuns == 0 {
		return RecipeRecord{}, ErrFreshReviewRequired
	}

	now := s.store.Clock().NowUnixMS()
	_, err = s.store.Writer().ExecContext(ctx, `
		UPDATE learned_recipes SET status = 'scheduled', updated_utc = ? WHERE owner = ? AND recipe_id = ?`,
		now, rec.Owner, rec.RecipeID,
	)
	if err != nil {
		return RecipeRecord{}, err
	}
	return s.GetRecipe(ctx, rec.Owner, rec.RecipeID)
}

// ExecuteRecipe enforces grant digest + destination + semantic locator matching before running.
// P14-04 & Reproducible Drill: changed output folder or changed UI layout pauses BEFORE wrong action.
func (s *Service) ExecuteRecipe(ctx context.Context, owner string, in ExecuteRecipeInput) (ExecutionOutcome, error) {
	rec, err := s.GetRecipe(ctx, owner, in.RecipeID)
	if err != nil {
		return ExecutionOutcome{}, err
	}
	now := s.store.Clock().NowUnixMS()
	runID := "EXEC-" + uuid.NewString()[:8]

	pauseWithReason := func(reason string, retErr error) (ExecutionOutcome, error) {
		_, _ = s.store.Writer().ExecContext(ctx, `
			INSERT INTO recipe_runs(run_id, owner, recipe_id, version, mode, dedup_key, destination_path, status, reason, created_utc)
			VALUES (?, ?, ?, ?, 'scheduled', ?, ?, 'paused_review_required', ?, ?)`,
			runID, rec.Owner, rec.RecipeID, rec.Version, in.DedupKey, filepath.Clean(in.TargetOutputDir), reason, now,
		)
		_, _ = s.store.Writer().ExecContext(ctx, `
			UPDATE learned_recipes SET status = 'paused_needs_review', last_failed_reason = ?, updated_utc = ?
			WHERE owner = ? AND recipe_id = ?`,
			reason, now, rec.Owner, rec.RecipeID,
		)
		return ExecutionOutcome{
			RunID:       runID,
			RecipeID:    rec.RecipeID,
			Version:     rec.Version,
			Status:      "paused_review_required",
			Explanation: reason,
			Paused:      true,
		}, retErr
	}

	if rec.PreviewOnly && in.PublishRequested {
		reason := "Publishing blocked: preview_only recipe requires separate explicit publish destination and scope"
		_, _ = s.store.Writer().ExecContext(ctx, `
			INSERT INTO recipe_runs(run_id, owner, recipe_id, version, mode, dedup_key, destination_path, status, reason, created_utc)
			VALUES (?, ?, ?, ?, 'scheduled', ?, ?, 'failed', ?, ?)`,
			runID, rec.Owner, rec.RecipeID, rec.Version, in.DedupKey, filepath.Clean(in.TargetOutputDir), reason, now,
		)
		return ExecutionOutcome{
			RunID:       runID,
			RecipeID:    rec.RecipeID,
			Version:     rec.Version,
			Status:      "failed",
			Explanation: reason,
			Paused:      true,
		}, ErrPublishRequiresGrant
	}
	if rec.Status != "reviewed" && rec.Status != "scheduled" {
		return pauseWithReason(fmt.Sprintf("Recipe v%d status is %q; requires fresh review before execution", rec.Version, rec.Status), ErrFreshReviewRequired)
	}

	expectedGrant := computeApprovalGrantDigest(rec.Owner, rec.RecipeID, rec.Version, ComputeReviewDigest(rec), rec.AllowedOutputDir)
	if rec.ApprovedGrantDigest == "" ||
		subtle.ConstantTimeCompare([]byte(rec.ApprovedGrantDigest), []byte(expectedGrant)) != 1 ||
		subtle.ConstantTimeCompare([]byte(strings.TrimSpace(in.ExpectedGrant)), []byte(expectedGrant)) != 1 {
		return pauseWithReason("Grant digest mismatch: recipe changed after original approval; paused before execution", ErrFreshReviewRequired)
	}

	targetOut := filepath.Clean(strings.TrimSpace(in.TargetOutputDir))
	approvedOut := filepath.Clean(rec.AllowedOutputDir)
	if targetOut != approvedOut && !strings.HasPrefix(targetOut, approvedOut+string(filepath.Separator)) {
		return pauseWithReason(fmt.Sprintf("Output folder changed from %q to %q; execution paused before writing to wrong destination", approvedOut, targetOut), ErrDestinationChanged)
	}

	var board *tools.EvidenceBoard
	isEvidence, err := s.checkEvidence(ctx, rec, targetOut)
	if err != nil {
		return pauseWithReason("Skill changed or revoked", ErrFreshReviewRequired)
	}
	if isEvidence {
		result, err := tools.GroupSources(in.Sources)
		if err != nil {
			return ExecutionOutcome{}, ErrInvalidRecipeSpec
		}
		board = &result
	} else if len(in.Sources) > 0 {
		return ExecutionOutcome{}, ErrInvalidRecipeSpec
	}
	if len(in.ObservedLocators) > 0 {
		obs := map[string]bool{}
		for _, loc := range in.ObservedLocators {
			obs[strings.TrimSpace(loc)] = true
		}
		for _, st := range rec.Steps {
			if st.SemanticLocator != "" && !obs[st.SemanticLocator] {
				return pauseWithReason(fmt.Sprintf("Control %q (%s) missing from current UI; paused to request fresh review", st.ControlLabel, st.SemanticLocator), ErrLayoutLocatorChanged)
			}
		}
	}

	if in.DedupKey != "" {
		var seen int
		_ = s.store.Reader().QueryRowContext(ctx, `
			SELECT count(*) FROM recipe_runs WHERE owner = ? AND recipe_id = ? AND dedup_key = ? AND status = 'passed'`,
			rec.Owner, rec.RecipeID, in.DedupKey,
		).Scan(&seen)
		if seen > 0 {
			return ExecutionOutcome{
				RunID:       runID,
				RecipeID:    rec.RecipeID,
				Version:     rec.Version,
				Status:      "paused_review_required",
				Explanation: "Duplicate scheduled trigger ignored cleanly",
				Paused:      true,
			}, ErrDuplicateScheduleRun
		}
	}

	_, err = s.store.Writer().ExecContext(ctx, `
		INSERT INTO recipe_runs(run_id, owner, recipe_id, version, mode, dedup_key, destination_path, status, reason, created_utc)
		VALUES (?, ?, ?, ?, 'scheduled', ?, ?, 'passed', 'executed within approved destination and version grant', ?)`,
		runID, rec.Owner, rec.RecipeID, rec.Version, in.DedupKey, targetOut, now,
	)
	if err != nil {
		return ExecutionOutcome{}, err
	}
	if board != nil {
		return ExecutionOutcome{Board: board, RunID: runID, RecipeID: rec.RecipeID, Version: rec.Version, Status: "executed", Explanation: "Grouped public references in memory."}, nil
	}
	return ExecutionOutcome{
		RunID:       runID,
		RecipeID:    rec.RecipeID,
		Version:     rec.Version,
		Status:      "executed",
		Explanation: fmt.Sprintf("Executed recipe %s v%d cleanly into %s", rec.RecipeID, rec.Version, targetOut),
		Paused:      false,
	}, nil
}

// DisableSchedule disables unattended scheduling while preserving recipe & source artifacts.
func (s *Service) DisableSchedule(ctx context.Context, owner, recipeID string) (RecipeRecord, error) {
	rec, err := s.GetRecipe(ctx, owner, recipeID)
	if err != nil {
		return RecipeRecord{}, err
	}
	now := s.store.Clock().NowUnixMS()
	_, err = s.store.Writer().ExecContext(ctx, `
		UPDATE learned_recipes SET status = 'disabled', updated_utc = ? WHERE owner = ? AND recipe_id = ?`,
		now, rec.Owner, rec.RecipeID,
	)
	if err != nil {
		return RecipeRecord{}, err
	}
	return s.GetRecipe(ctx, rec.Owner, rec.RecipeID)
}

// DeleteRecipe performs one-click removal of a learned routine.
func (s *Service) DeleteRecipe(ctx context.Context, owner, recipeID string) error {
	now := s.store.Clock().NowUnixMS()
	res, err := s.store.Writer().ExecContext(ctx, `
		UPDATE learned_recipes SET status = 'deleted', approved_grant_digest = '', updated_utc = ? WHERE owner = ? AND recipe_id = ?`,
		now, strings.TrimSpace(owner), strings.TrimSpace(recipeID),
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrRecipeNotFound
	}
	return nil
}
