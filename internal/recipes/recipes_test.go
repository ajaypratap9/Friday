package recipes_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/recipes"
	"github.com/ajay/friday/internal/store"
)

func openTestRecipes(t *testing.T) (*recipes.Service, context.Context) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_601_000_000)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "recipes.db"), clk, store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.EnsureOwner(ctx, "ajay", "Ajay"); err != nil {
		t.Fatalf("ensure owner: %v", err)
	}
	return recipes.NewService(st), ctx
}

func TestP14_02TeachModeExcludesPasswordAndKeystrokes(t *testing.T) {
	svc, ctx := openTestRecipes(t)
	sess, err := svc.StartTeachSession(ctx, "ajay")
	if err != nil {
		t.Fatalf("StartTeachSession: %v", err)
	}
	if !sess.IndicatorVisible || !sess.StopControlVisible || sess.Status != "recording" {
		t.Fatalf("expected visible recording indicator & stop control, got %+v", sess)
	}

	// Normal UI click step recorded semantically (raw keystrokes stripped).
	sess, paused, err := svc.RecordDemoEvent(ctx, "ajay", sess.SessionID, recipes.DemoEvent{
		AppLabel:        "Calc",
		ControlLabel:    "Export Report",
		SemanticLocator: "calc.menu.export",
		Operation:       "export_file",
		ParamSlot:       "output_dir",
		SampleValue:     "/tmp/friday-exports",
		Expectation:     "PDF written inside output_dir",
		RawKeystrokes:   "ctrl+e",
	})
	if err != nil || paused {
		t.Fatalf("normal step unexpected error/pause: %v %v", err, paused)
	}

	// P14-02: Demo crosses password prompt -> pauses automatically & drops password/keystrokes.
	sess, paused, err = svc.RecordDemoEvent(ctx, "ajay", sess.SessionID, recipes.DemoEvent{
		AppLabel:        "Portal",
		ControlLabel:    "Owner Password Input",
		SemanticLocator: "auth.password.field",
		FieldKind:       "password",
		Operation:       "type_secret",
		SampleValue:     "SuperSecretPass!99",
		RawKeystrokes:   "S u p e r S e c r e t P a s s ! 9 9",
	})
	if err != nil || !paused || sess.Status != "paused_sensitive" {
		t.Fatalf("expected recording to pause on password field, got paused=%v status=%s err=%v", paused, sess.Status, err)
	}

	// Compile stops raw capture cleanly and builds editable recipe with ZERO password content.
	rec, err := svc.StopAndCompile(ctx, "ajay", sess.SessionID, "Monthly Report Export", "/tmp/friday-exports", "")
	if err != nil {
		t.Fatalf("StopAndCompile: %v", err)
	}
	if len(rec.Steps) != 1 {
		t.Fatalf("expected only non-sensitive step compiled, got %d", len(rec.Steps))
	}
	for _, st := range rec.Steps {
		if st.ControlLabel == "Owner Password Input" || st.Params["slot"] == "SuperSecretPass!99" {
			t.Fatalf("password leaked into compiled recipe step: %+v", st)
		}
	}
}

func TestP14_04AndReproducibleDrillTargetChangePausesBeforeWrongDestination(t *testing.T) {
	svc, ctx := openTestRecipes(t)
	axe, err := svc.CompileAxeAnimationRecipe(ctx, recipes.AxeAnimationInput{
		Owner:               "ajay",
		SampleClipPath:      "/tmp/clips/axe-sample.mp4",
		AllowedOutputDir:    "/tmp/axe-previews",
		DurationMs:          18_500,
		TranscriptPermitted: true,
		Captions:            []string{"Frame 1", "Frame 2"},
	})
	if err != nil {
		t.Fatalf("CompileAxeAnimationRecipe: %v", err)
	}
	if !axe.PreviewOnly {
		t.Fatalf("Axe Animation recipe must start preview_only=true")
	}

	// Step 5: Dry run must pass before scheduling.
	dryOK, err := svc.DryRun(ctx, "ajay", axe.RecipeID, recipes.DryRunInput{
		SampleInputsPresent: true,
		OutputDir:           "/tmp/axe-previews",
		ObservedLocators:    []string{"probe.clip.duration", "axe.caption.preview"},
	})
	if err != nil || !dryOK.Passed {
		t.Fatalf("expected dry run pass, got %+v err=%v", dryOK, err)
	}

	approved, err := svc.ReviewAndApproveRecipe(ctx, "ajay", axe.RecipeID, axe.ReviewDigest)
	if err != nil {
		t.Fatalf("ReviewAndApproveRecipe: %v", err)
	}
	scheduled, err := svc.ScheduleRecipe(ctx, "ajay", axe.RecipeID, approved.Version)
	if err != nil || scheduled.Status != "scheduled" {
		t.Fatalf("ScheduleRecipe: %v status=%s", err, scheduled.Status)
	}

	// Separate explicit publish remains blocked while preview_only=true.
	if _, err := svc.ExecuteRecipe(ctx, "ajay", recipes.ExecuteRecipeInput{
		RecipeID:         axe.RecipeID,
		ExpectedGrant:    approved.ApprovedGrantDigest,
		TargetOutputDir:  "/tmp/axe-previews",
		PublishRequested: true,
	}); !errors.Is(err, recipes.ErrPublishRequiresGrant) {
		t.Fatalf("expected ErrPublishRequiresGrant when preview_only=true, got %v", err)
	}

	// Reproducible Drill & P14-04: Changed output folder -> original grant MUST NOT write to changed path.
	outcome, err := svc.ExecuteRecipe(ctx, "ajay", recipes.ExecuteRecipeInput{
		RecipeID:         axe.RecipeID,
		ExpectedGrant:    approved.ApprovedGrantDigest,
		TargetOutputDir:  "/tmp/other-wrong-folder",
		ObservedLocators: []string{"probe.clip.duration", "axe.caption.preview"},
	})
	if !errors.Is(err, recipes.ErrDestinationChanged) || !outcome.Paused {
		t.Fatalf("expected ErrDestinationChanged & paused=true, got %v %+v", err, outcome)
	}

	// Recipe target edit bumps version and invalidates old schedule & grant automatically.
	v2, err := svc.CreateOrUpdateRecipe(ctx, recipes.CreateRecipeInput{
		Owner:            "ajay",
		RecipeID:         axe.RecipeID,
		Name:             axe.Name,
		Steps:            axe.Steps,
		AllowedOutputDir: "/tmp/axe-previews-v2",
		PreviewOnly:      true,
	})
	if err != nil || v2.Version != 2 || v2.ApprovedGrantDigest != "" {
		t.Fatalf("expected version 2 draft with cleared grant, got %+v err=%v", v2, err)
	}
	if _, err := svc.ExecuteRecipe(ctx, "ajay", recipes.ExecuteRecipeInput{
		RecipeID:        axe.RecipeID,
		ExpectedGrant:   approved.ApprovedGrantDigest,
		TargetOutputDir: "/tmp/axe-previews-v2",
	}); !errors.Is(err, recipes.ErrFreshReviewRequired) {
		t.Fatalf("expected old grant blocked on v2, got %v", err)
	}

	// Disable schedule preserves recipe; delete removes it cleanly.
	disabled, err := svc.DisableSchedule(ctx, "ajay", axe.RecipeID)
	if err != nil || disabled.Status != "disabled" {
		t.Fatalf("expected disabled status, got %v %+v", err, disabled)
	}
	if err := svc.DeleteRecipe(ctx, "ajay", axe.RecipeID); err != nil {
		t.Fatalf("DeleteRecipe: %v", err)
	}
}
