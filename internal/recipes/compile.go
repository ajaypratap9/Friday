// Package recipes implements Phase 14 Teach mode session capture, sensitive-field pausing,
// semantic recipe compilation, the Axe Animation pipeline, dry-run validation, and
// drift-safe execution guards (R18, P14-02, P14-04).
package recipes

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/policy"
	"github.com/ajay/friday/internal/store"
)

var (
	ErrSessionNotFound       = errors.New("teach session not found")
	ErrInvalidRecipeSpec     = errors.New("valid name, steps, and allowed_output_dir are required")
	ErrRecipeNotFound        = errors.New("recipe not found")
	ErrFreshReviewRequired   = errors.New("recipe changed or not reviewed at current version; dry run and owner review required")
	ErrDestinationChanged    = errors.New("target output directory or destination changed after approval; pausing before wrong destination")
	ErrLayoutLocatorChanged  = errors.New("semantic UI control locator changed since review; fresh review required")
	ErrDuplicateScheduleRun  = errors.New("duplicate trigger ignored cleanly for already-executed recipe window")
	ErrPublishRequiresGrant  = errors.New("Axe Animation preview is private by default; publishing requires separate explicit destination and scope")
)

type TeachSession struct {
	Owner                string      `json:"owner"`
	SessionID            string      `json:"session_id"`
	Status               string      `json:"status"` // recording, paused_sensitive, stopped, discarded
	IndicatorVisible     bool        `json:"indicator_visible"`
	StopControlVisible   bool        `json:"stop_control_visible"`
	Events               []DemoEvent `json:"events"`
	PausedSensitiveCount int         `json:"paused_sensitive_count"`
	RawTraceDiscarded    bool        `json:"raw_trace_discarded"`
	CreatedUTC           int64       `json:"created_utc"`
	UpdatedUTC           int64       `json:"updated_utc"`
}

// DemoEvent represents a single captured action during an explicit Teach session.
type DemoEvent struct {
	AppLabel        string `json:"app_label"`
	ControlLabel    string `json:"control_label"`
	SemanticLocator string `json:"semantic_locator"`
	FieldKind       string `json:"field_kind,omitempty"` // normal, password, payment, otp, token
	Operation       string `json:"operation"`
	ParamSlot       string `json:"param_slot,omitempty"`
	SampleValue     string `json:"sample_value,omitempty"`
	Expectation     string `json:"expectation"`
	RawKeystrokes   string `json:"raw_keystrokes,omitempty"` // Dropped/never persisted
}

type RecipeStep struct {
	StepIndex       int               `json:"step_index"`
	AppLabel        string            `json:"app_label"`
	ControlLabel    string            `json:"control_label"`
	SemanticLocator string            `json:"semantic_locator"`
	Operation       string            `json:"operation"`
	ParamSlot       string            `json:"param_slot,omitempty"`
	Params          map[string]string `json:"params,omitempty"`
	Expectation     string            `json:"expectation"`
}

type RecipeRecord struct {
	Owner               string            `json:"owner"`
	RecipeID            string            `json:"recipe_id"`
	Name                string            `json:"name"`
	Version             int               `json:"version"`
	Steps               []RecipeStep      `json:"steps"`
	Params              map[string]string `json:"params"`
	AllowedOutputDir    string            `json:"allowed_output_dir"`
	DestinationURI      string            `json:"destination_uri,omitempty"`
	TranscriptPermitted bool              `json:"transcript_permitted"`
	PreviewOnly         bool              `json:"preview_only"`
	Status              string            `json:"status"`
	ReviewDigest        string            `json:"review_digest"`
	ApprovedGrantDigest string            `json:"approved_grant_digest,omitempty"`
	LastFailedReason    string            `json:"last_failed_reason,omitempty"`
	CreatedUTC          int64             `json:"created_utc"`
	UpdatedUTC          int64             `json:"updated_utc"`
}

type Service struct {
	store *store.Store
}

func NewService(st *store.Store) *Service {
	return &Service{store: st}
}

func isSensitiveDemoEvent(ev DemoEvent) bool {
	fk := strings.ToLower(strings.TrimSpace(ev.FieldKind))
	if fk == "password" || fk == "payment" || fk == "otp" || fk == "token" || fk == "pin" {
		return true
	}
	lbl := strings.ToLower(ev.ControlLabel + " " + ev.SemanticLocator)
	if strings.Contains(lbl, "password") || strings.Contains(lbl, "passcode") ||
		strings.Contains(lbl, "cvv") || strings.Contains(lbl, "credit card") ||
		strings.Contains(lbl, "payment") || strings.Contains(lbl, "otp") {
		return true
	}
	return policy.ContainsPotentialSecret(ev.SampleValue) || policy.ContainsPotentialSecret(ev.RawKeystrokes)
}

// StartTeachSession opens an explicit user-initiated demonstration capture with visible indicator & stop button.
func (s *Service) StartTeachSession(ctx context.Context, owner string) (TeachSession, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return TeachSession{}, ErrInvalidRecipeSpec
	}
	now := s.store.Clock().NowUnixMS()
	sess := TeachSession{
		Owner:              owner,
		SessionID:          "TEACH-" + uuid.NewString()[:8],
		Status:             "recording",
		IndicatorVisible:   true,
		StopControlVisible: true,
		Events:             []DemoEvent{},
		CreatedUTC:         now,
		UpdatedUTC:         now,
	}
	_, err := s.store.Writer().ExecContext(ctx, `
		INSERT INTO teach_sessions(owner, session_id, status, indicator_visible, stop_control_visible, events_json, paused_sensitive_count, created_utc, updated_utc)
		VALUES (?, ?, 'recording', 1, 1, '[]', 0, ?, ?)`,
		sess.Owner, sess.SessionID, now, now,
	)
	if err != nil {
		return TeachSession{}, err
	}
	return sess, nil
}

// RecordDemoEvent appends an app-level semantic event cleanly. P14-02: if the event crosses
// a password, payment, or secret prompt, recording pauses immediately and drops raw keystrokes/values.
func (s *Service) RecordDemoEvent(ctx context.Context, owner, sessionID string, ev DemoEvent) (TeachSession, bool, error) {
	sess, err := s.getTeachSession(ctx, owner, sessionID)
	if err != nil {
		return TeachSession{}, false, err
	}
	if sess.Status == "stopped" || sess.Status == "discarded" {
		return TeachSession{}, false, fmt.Errorf("teach session %s already %s", sessionID, sess.Status)
	}

	now := s.store.Clock().NowUnixMS()
	if isSensitiveDemoEvent(ev) {
		sess.Status = "paused_sensitive"
		sess.PausedSensitiveCount++
		sess.UpdatedUTC = now
		_, err := s.store.Writer().ExecContext(ctx, `
			UPDATE teach_sessions
			SET status = 'paused_sensitive', paused_sensitive_count = ?, updated_utc = ?
			WHERE owner = ? AND session_id = ?`,
			sess.PausedSensitiveCount, now, sess.Owner, sess.SessionID,
		)
		return sess, true, err
	}

	// Never store raw keystrokes; prefer semantic labels and slot names.
	ev.RawKeystrokes = ""
	if policy.ContainsPotentialSecret(ev.Expectation) {
		ev.Expectation = "[redacted]"
	}
	sess.Status = "recording"
	sess.Events = append(sess.Events, ev)
	sess.UpdatedUTC = now
	evBytes, _ := json.Marshal(sess.Events)
	_, err = s.store.Writer().ExecContext(ctx, `
		UPDATE teach_sessions
		SET status = 'recording', events_json = ?, updated_utc = ?
		WHERE owner = ? AND session_id = ?`,
		string(evBytes), now, sess.Owner, sess.SessionID,
	)
	return sess, false, err
}

// StopAndCompile converts captured semantic demo events into an editable typed recipe
// and discards raw capture history once compiled.
func (s *Service) StopAndCompile(
	ctx context.Context,
	owner, sessionID, recipeName, allowedOutputDir, destinationURI string,
) (RecipeRecord, error) {
	sess, err := s.getTeachSession(ctx, owner, sessionID)
	if err != nil {
		return RecipeRecord{}, err
	}
	if len(sess.Events) == 0 {
		return RecipeRecord{}, ErrInvalidRecipeSpec
	}

	steps := make([]RecipeStep, 0, len(sess.Events))
	params := map[string]string{}
	for i, ev := range sess.Events {
		stepParams := map[string]string{}
		if ev.ParamSlot != "" {
			stepParams["slot"] = ev.ParamSlot
			if ev.SampleValue != "" {
				params[ev.ParamSlot] = ev.SampleValue
			}
		}
		steps = append(steps, RecipeStep{
			StepIndex:       i + 1,
			AppLabel:        strings.TrimSpace(ev.AppLabel),
			ControlLabel:    strings.TrimSpace(ev.ControlLabel),
			SemanticLocator: strings.TrimSpace(ev.SemanticLocator),
			Operation:       strings.TrimSpace(ev.Operation),
			ParamSlot:       strings.TrimSpace(ev.ParamSlot),
			Params:          stepParams,
			Expectation:     strings.TrimSpace(ev.Expectation),
		})
	}

	rec, err := s.CreateOrUpdateRecipe(ctx, CreateRecipeInput{
		Owner:            owner,
		Name:             recipeName,
		Steps:            steps,
		Params:           params,
		AllowedOutputDir: allowedOutputDir,
		DestinationURI:   destinationURI,
		PreviewOnly:      true,
	})
	if err != nil {
		return RecipeRecord{}, err
	}

	now := s.store.Clock().NowUnixMS()
	_, _ = s.store.Writer().ExecContext(ctx, `
		UPDATE teach_sessions
		SET status = 'discarded', events_json = '[]', indicator_visible = 0, updated_utc = ?
		WHERE owner = ? AND session_id = ?`,
		now, sess.Owner, sess.SessionID,
	)
	return rec, nil
}

type AxeAnimationInput struct {
	Owner               string   `json:"-"`
	SampleClipPath      string   `json:"sample_clip_path"`
	AllowedOutputDir    string   `json:"allowed_output_dir"`
	DurationMs          int64    `json:"duration_ms"`
	TranscriptPermitted bool     `json:"transcript_permitted"`
	Captions            []string `json:"captions"`
}

// CompileAxeAnimationRecipe creates the verified Step 3 private preview recipe from an owner sample clip.
// Publishing stays disabled (`PreviewOnly: true`) until explicit owner publish destination & scope.
func (s *Service) CompileAxeAnimationRecipe(ctx context.Context, in AxeAnimationInput) (RecipeRecord, error) {
	if strings.TrimSpace(in.SampleClipPath) == "" || strings.TrimSpace(in.AllowedOutputDir) == "" || in.DurationMs <= 0 {
		return RecipeRecord{}, ErrInvalidRecipeSpec
	}
	steps := []RecipeStep{
		{
			StepIndex:       1,
			AppLabel:        "MediaProbe",
			ControlLabel:    "Inspect Clip Duration",
			SemanticLocator: "probe.clip.duration",
			Operation:       "media.inspect_clip",
			ParamSlot:       "sample_clip",
			Expectation:     fmt.Sprintf("duration_ms=%d", in.DurationMs),
		},
		{
			StepIndex:       2,
			AppLabel:        "CaptionEngine",
			ControlLabel:    "Generate Private Preview Captions",
			SemanticLocator: "axe.caption.preview",
			Operation:       "media.render_private_preview",
			ParamSlot:       "output_dir",
			Params: map[string]string{
				"transcript_permitted": fmt.Sprintf("%t", in.TranscriptPermitted),
				"caption_count":        fmt.Sprintf("%d", len(in.Captions)),
			},
			Expectation: fmt.Sprintf("private preview verified within +-100ms of %dms", in.DurationMs),
		},
	}
	return s.CreateOrUpdateRecipe(ctx, CreateRecipeInput{
		Owner:               in.Owner,
		RecipeID:            "RCP-AXE-" + uuid.NewString()[:6],
		Name:                "Axe Animation Private Preview",
		Steps:               steps,
		Params:              map[string]string{"sample_clip": filepath.Clean(in.SampleClipPath), "output_dir": filepath.Clean(in.AllowedOutputDir)},
		AllowedOutputDir:    in.AllowedOutputDir,
		TranscriptPermitted: in.TranscriptPermitted,
		PreviewOnly:         true,
	})
}

type CreateRecipeInput struct {
	Owner               string            `json:"-"`
	RecipeID            string            `json:"recipe_id,omitempty"`
	Name                string            `json:"name"`
	Steps               []RecipeStep      `json:"steps"`
	Params              map[string]string `json:"params,omitempty"`
	AllowedOutputDir    string            `json:"allowed_output_dir"`
	DestinationURI      string            `json:"destination_uri,omitempty"`
	TranscriptPermitted bool              `json:"transcript_permitted,omitempty"`
	PreviewOnly         bool              `json:"preview_only"`
}

// ComputeReviewDigest derives an immutable hash of steps, locators, parameters, and target directory.
func ComputeReviewDigest(r RecipeRecord) string {
	stepsB, _ := json.Marshal(r.Steps)
	paramsB, _ := json.Marshal(r.Params)
	payload := strings.Join([]string{
		r.Owner,
		r.RecipeID,
		r.Name,
		fmt.Sprintf("%d", r.Version),
		string(stepsB),
		string(paramsB),
		filepath.Clean(r.AllowedOutputDir),
		strings.TrimSpace(r.DestinationURI),
		fmt.Sprintf("%t", r.PreviewOnly),
	}, "|")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

// CreateOrUpdateRecipe writes a new draft recipe or bumps version on update (invalidating prior review).
func (s *Service) CreateOrUpdateRecipe(ctx context.Context, in CreateRecipeInput) (RecipeRecord, error) {
	in.Owner = strings.TrimSpace(in.Owner)
	in.Name = strings.TrimSpace(in.Name)
	in.AllowedOutputDir = strings.TrimSpace(in.AllowedOutputDir)
	if in.Owner == "" || in.Name == "" || len(in.Steps) == 0 || in.AllowedOutputDir == "" || strings.Contains(in.AllowedOutputDir, "..") {
		return RecipeRecord{}, ErrInvalidRecipeSpec
	}
	if in.Params == nil {
		in.Params = map[string]string{}
	}
	// Strip any accidentally leaked secret pattern before saving recipe metadata.
	for _, st := range in.Steps {
		if policy.ContainsPotentialSecret(st.ControlLabel) || policy.ContainsPotentialSecret(st.SemanticLocator) || policy.ContainsPotentialSecret(st.Expectation) {
			return RecipeRecord{}, fmt.Errorf("%w: step contains sensitive token pattern", ErrInvalidRecipeSpec)
		}
	}
	for k, v := range in.Params {
		if policy.ContainsPotentialSecret(v) {
			return RecipeRecord{}, fmt.Errorf("%w: parameter %s contains sensitive secret", ErrInvalidRecipeSpec, k)
		}
	}

	recipeID := strings.TrimSpace(in.RecipeID)
	if recipeID == "" {
		recipeID = "RCP-" + uuid.NewString()[:8]
	}
	now := s.store.Clock().NowUnixMS()
	version := 1
	updating := false
	if existing, err := s.GetRecipe(ctx, in.Owner, recipeID); err == nil {
		updating = true
		version = existing.Version + 1
	} else if !errors.Is(err, ErrRecipeNotFound) {
		return RecipeRecord{}, err
	}

	rec := RecipeRecord{
		Owner:               in.Owner,
		RecipeID:            recipeID,
		Name:                in.Name,
		Version:             version,
		Steps:               in.Steps,
		Params:              in.Params,
		AllowedOutputDir:    filepath.Clean(in.AllowedOutputDir),
		DestinationURI:      strings.TrimSpace(in.DestinationURI),
		TranscriptPermitted: in.TranscriptPermitted,
		PreviewOnly:         in.PreviewOnly,
		Status:              "draft",
		CreatedUTC:          now,
		UpdatedUTC:          now,
	}
	rec.ReviewDigest = ComputeReviewDigest(rec)
	stepsJSON, _ := json.Marshal(rec.Steps)
	paramsJSON, _ := json.Marshal(rec.Params)
	tp, po := 0, 0
	if rec.TranscriptPermitted {
		tp = 1
	}
	if rec.PreviewOnly {
		po = 1
	}

	if updating {
		_, err := s.store.Writer().ExecContext(ctx, `
			UPDATE learned_recipes SET
				name = ?, version = ?, steps_json = ?, params_json = ?, allowed_output_dir = ?,
				destination_uri = ?, transcript_permitted = ?, preview_only = ?, status = 'draft',
				review_digest = ?, approved_grant_digest = '', last_failed_reason = '', updated_utc = ?
			WHERE owner = ? AND recipe_id = ?`,
			rec.Name, rec.Version, string(stepsJSON), string(paramsJSON), rec.AllowedOutputDir,
			rec.DestinationURI, tp, po, rec.ReviewDigest, now, rec.Owner, rec.RecipeID,
		)
		if err != nil {
			return RecipeRecord{}, err
		}
		return s.GetRecipe(ctx, rec.Owner, rec.RecipeID)
	}

	_, err := s.store.Writer().ExecContext(ctx, `
		INSERT INTO learned_recipes(
			owner, recipe_id, name, version, steps_json, params_json, allowed_output_dir,
			destination_uri, transcript_permitted, preview_only, status, review_digest,
			approved_grant_digest, created_utc, updated_utc
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'draft', ?, '', ?, ?)`,
		rec.Owner, rec.RecipeID, rec.Name, rec.Version, string(stepsJSON), string(paramsJSON), rec.AllowedOutputDir,
		rec.DestinationURI, tp, po, rec.ReviewDigest, now, now,
	)
	if err != nil {
		return RecipeRecord{}, err
	}
	return rec, nil
}

func (s *Service) getTeachSession(ctx context.Context, owner, sessionID string) (TeachSession, error) {
	var sess TeachSession
	var evJSON string
	var indInt, stopInt int
	err := s.store.Reader().QueryRowContext(ctx, `
		SELECT owner, session_id, status, indicator_visible, stop_control_visible, events_json, paused_sensitive_count, created_utc, updated_utc
		FROM teach_sessions WHERE owner = ? AND session_id = ?`,
		strings.TrimSpace(owner), strings.TrimSpace(sessionID),
	).Scan(&sess.Owner, &sess.SessionID, &sess.Status, &indInt, &stopInt, &evJSON, &sess.PausedSensitiveCount, &sess.CreatedUTC, &sess.UpdatedUTC)
	if errors.Is(err, sql.ErrNoRows) {
		return TeachSession{}, ErrSessionNotFound
	}
	if err != nil {
		return TeachSession{}, err
	}
	sess.IndicatorVisible = indInt == 1
	sess.StopControlVisible = stopInt == 1
	sess.RawTraceDiscarded = sess.Status == "discarded"
	_ = json.Unmarshal([]byte(evJSON), &sess.Events)
	return sess, nil
}
