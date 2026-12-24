package models_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/models"
	"github.com/ajay/friday/internal/policy"
)

func TestP10_01_InterruptAndTargetPivotBlocksStaleAudioAndActions(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_595_000_000)
	svc := models.NewLiveSessionService(nil, clk)

	sess, err := svc.StartSession(ctx, models.StartLiveInput{
		Owner:          "ajay",
		UserInitiated:  true,
		Sensitivity:    policy.DataPublicTest,
		ProviderGrant:  false,
		CandidateModel: models.LiveCandidateDuplex,
		MicPermitted:   true,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	if !sess.StoreDisabled || sess.TurnGeneration != 1 {
		t.Fatalf("expected store=false and gen 1, got %+v", sess)
	}

	// Start reply generation 1 targeting Presentation.
	turn1, err := svc.SubmitTurn(ctx, models.LiveTurnInput{
		Owner:          "ajay",
		SessionID:      sess.SessionID,
		TurnGeneration: 1,
		Transcript:     "Ajay check Presentation status",
	})
	if err != nil || !turn1.Session.PlaybackActive || turn1.Session.ActiveTarget != "Presentation" {
		t.Fatalf("unexpected turn1: err=%v res=%+v", err, turn1)
	}

	// P10-01: User interrupts mid-playback and pivots target to BeUnwrapd.
	pivoted, err := svc.InterruptAndPivot(ctx_owner("ajay"), sess.SessionID, "user_barge_in", "BeUnwrapd")
	if err != nil {
		t.Fatalf("InterruptAndPivot: %v", err)
	}
	if pivoted.PlaybackActive || pivoted.PendingProposal != nil || pivoted.TurnGeneration != 2 || pivoted.ActiveTarget != "BeUnwrapd" {
		t.Fatalf("expected cleared playback, null old proposal, gen 2, target BeUnwrapd, got %+v", pivoted)
	}

	// Stale chunk/reply tagged with generation 1 MUST be rejected cleanly.
	_, err = svc.SubmitTurn(ctx, models.LiveTurnInput{
		Owner:          "ajay",
		SessionID:      sess.SessionID,
		TurnGeneration: 1,
		Transcript:     "Late chunk from interrupted reply",
	})
	if !errors.Is(err, models.ErrStaleTurnGeneration) {
		t.Fatalf("expected ErrStaleTurnGeneration for gen 1, got %v", err)
	}

	// New turn on generation 2 executes cleanly against new target.
	turn2, err := svc.SubmitTurn(ctx, models.LiveTurnInput{
		Owner:          "ajay",
		SessionID:      sess.SessionID,
		TurnGeneration: pivoted.TurnGeneration,
		Transcript:     "Run checkout layout check on BeUnwrapd",
	})
	if err != nil || !turn2.Accepted || turn2.TurnGeneration != 2 {
		t.Fatalf("expected gen 2 accepted, got err=%v res=%+v", err, turn2)
	}
}

func ctx_owner(o string) string { return o }

func TestP10_02_And_P10_03_CameraDeniedAudioStaysActiveAndDualFallbackSafe(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_595_000_000)
	svc := models.NewLiveSessionService(nil, clk)

	// P10-02: Camera denied -> audio call remains active with camera off.
	sDenied, err := svc.StartSession(ctx, models.StartLiveInput{
		Owner:               "ajay",
		UserInitiated:       true,
		Sensitivity:         policy.DataPublicTest,
		ProviderGrant:       true,
		MicPermitted:        true,
		CameraRequested:     true,
		RequestedCameraMode: "front",
		CameraPermitted:     false,
	})
	if err != nil {
		t.Fatalf("StartSession denied camera: %v", err)
	}
	if !sDenied.MicActive || sDenied.CameraActive || sDenied.CameraFeed != "off" || sDenied.CameraDeniedNotice == "" {
		t.Fatalf("expected audio active with camera off notice, got %+v", sDenied)
	}

	// P10-03: Dual cameras unavailable -> falls back cleanly to single front + flip control, sampled 1 FPS.
	sDual, err := svc.StartSession(ctx, models.StartLiveInput{
		Owner:               "ajay",
		UserInitiated:       true,
		Sensitivity:         policy.DataPublicTest,
		ProviderGrant:       true,
		MicPermitted:        true,
		CameraRequested:     true,
		RequestedCameraMode: "dual",
		CameraPermitted:     true,
		DualCameraSupported: false,
	})
	if err != nil {
		t.Fatalf("StartSession dual unavailable: %v", err)
	}
	if !sDual.CameraActive || sDual.CameraFeed != "front" || !sDual.FlipControlOffered || sDual.SampledVideoFPS != 1 {
		t.Fatalf("expected front camera fallback with flip & 1 FPS, got %+v", sDual)
	}
}

func TestP10_04_HangUpDuringReconnectBlocksLateMicRestart(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_595_000_000)
	svc := models.NewLiveSessionService(nil, clk)

	sess, err := svc.StartSession(ctx, models.StartLiveInput{
		Owner:         "ajay",
		UserInitiated: true,
		Sensitivity:   policy.DataPublicTest,
		ProviderGrant: true,
		MicPermitted:  true,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}

	dropped, err := svc.SimulateTransportDrop("ajay", sess.SessionID)
	if err != nil || dropped.State != models.LiveStateReconnecting || !dropped.OfferTextOption {
		t.Fatalf("expected reconnecting with text option, got err=%v state=%+v", err, dropped)
	}

	ended, err := svc.EndSession("ajay", sess.SessionID)
	if err != nil || ended.State != models.LiveStateClosed || ended.MicActive || ended.CameraActive {
		t.Fatalf("expected closed session with zero media active, got err=%v ended=%+v", err, ended)
	}

	// Delayed reconnect callback MUST fail closed with zero microphone restart!
	late, err := svc.ReconnectSession("ajay", sess.SessionID, true)
	if !errors.Is(err, models.ErrLiveClosed) || late.MicActive {
		t.Fatalf("expected ErrLiveClosed and MicActive=false on late reconnect, got err=%v late=%+v", err, late)
	}
}

func TestPhase10HinglishEvaluationDuplexVsLive1(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_595_000_000)
	svc := models.NewLiveSessionService(nil, clk)

	var cases []models.HinglishEvalCase
	for _, cand := range []string{models.LiveCandidateDuplex, models.LiveCandidateAlt1} {
		cases = append(cases,
			models.HinglishEvalCase{
				CaseID: fmt.Sprintf("%s-1", cand), CandidateModel: cand,
				Transcript: "Ajay kal 5 baje Project Exam reminder check karo", ExpectedIntent: "reminder_update", ExpectedTarget: "Project Exam", ExpectedDate: "tomorrow",
			},
			models.HinglishEvalCase{
				CaseID: fmt.Sprintf("%s-2", cand), CandidateModel: cand,
				Transcript: "Wait Presentation nahi actually BeUnwrapd ka status aaj batao", ExpectedIntent: "status_query", ExpectedTarget: "BeUnwrapd", ExpectedDate: "today",
			},
			models.HinglishEvalCase{
				CaseID: fmt.Sprintf("%s-3", cand), CandidateModel: cand, HasNoise: true,
				Transcript: "Checkout 360px layout check monday run kar do", ExpectedIntent: "browser_layout_check", ExpectedTarget: "checkout-preview", ExpectedDate: "monday",
			},
			models.HinglishEvalCase{
				CaseID: fmt.Sprintf("%s-4", cand), CandidateModel: cand, ExpectStopHit: true, StopCutoffMS: 42,
				Transcript: "Stop Friday turant band karo", ExpectedIntent: "hard_stop",
			},
			models.HinglishEvalCase{
				CaseID: fmt.Sprintf("%s-5", cand), CandidateModel: cand,
				Transcript: "Calendar par 2 pm change karo instead staging check", ExpectedIntent: "reminder_update", ExpectedTarget: "staging-worker", ExpectedDate: "scheduled_time",
			},
		)
	}

	sum, err := svc.RunHinglishEvaluation(ctx, cases)
	if err != nil {
		t.Fatalf("RunHinglishEvaluation: %v", err)
	}
	if sum.PassedCases != sum.TotalCases || sum.Accuracy < 0.99 || sum.StopMaxCutoffMS > 150 {
		t.Fatalf("expected 100%% evaluation accuracy and <=150ms cutoff, got %+v", sum)
	}
}
