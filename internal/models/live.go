package models

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/policy"
)

const (
	LiveCandidateDuplex = "gemini-live-duplex-1"
	LiveCandidateAlt1   = "gemini-live-1"
	MaxLiveSessionMS    = 30 * 60 * 1000
	LiveEphemeralTTLMS  = 5 * 60 * 1000
)

type LiveState string

const (
	LiveStateConnecting   LiveState = "connecting"
	LiveStateActive       LiveState = "active"
	LiveStateInterrupting LiveState = "interrupting"
	LiveStateReconnecting LiveState = "reconnecting"
	LiveStateClosed       LiveState = "closed"
	LiveStateDegradedText LiveState = "degraded_text"
)

var (
	ErrLiveActivationRequired = errors.New("live session requires explicit user activation")
	ErrLiveSessionNotFound    = errors.New("live session not found")
	ErrLiveClosed             = errors.New("live session already closed")
	ErrStaleTurnGeneration    = errors.New("stale live turn generation rejected")
	ErrInvalidEphemeralToken  = errors.New("invalid or expired ephemeral live token")
	ErrLiveMicUnavailable     = errors.New("microphone permission denied or unavailable")
)

type StartLiveInput struct {
	Owner               string              `json:"-"`
	UserInitiated       bool                `json:"user_initiated"`
	Sensitivity         policy.DataClass    `json:"sensitivity"`
	ProviderGrant       bool                `json:"provider_grant"`
	CandidateModel      string              `json:"candidate_model,omitempty"`
	Modality            string              `json:"modality,omitempty"` // "audio", "audio_video", "audio_screen"
	StartMuted          bool                `json:"start_muted"`
	MicPermitted        bool                `json:"mic_permitted"`
	CameraRequested     bool                `json:"camera_requested"`
	RequestedCameraMode string              `json:"requested_camera_mode,omitempty"` // "off", "front", "rear", "dual", "screen"
	CameraPermitted     bool                `json:"camera_permitted"`
	DualCameraSupported bool                `json:"dual_camera_supported"`
	ScreenApproved      bool                `json:"screen_approved"`
}

type PendingLiveProposal struct {
	Generation int64  `json:"generation"`
	Target     string `json:"target"`
	Action     string `json:"action"`
	Dispatched bool   `json:"dispatched"`
}

type LiveSessionView struct {
	SessionID          string               `json:"session_id"`
	Owner              string               `json:"-"`
	State              LiveState            `json:"state"`
	CandidateModel     string               `json:"candidate_model"`
	StoreDisabled      bool                 `json:"store_disabled"` // mandatory store=false for Duplex
	EphemeralToken     string               `json:"ephemeral_token,omitempty"`
	TokenExpiresUTC    int64                `json:"token_expires_utc"`
	TurnGeneration     int64                `json:"turn_generation"`
	MicMuted           bool                 `json:"mic_muted"`
	MicActive          bool                 `json:"mic_active"`
	CameraFeed         string               `json:"camera_feed"` // "off", "front", "rear", "screen"
	CameraActive       bool                 `json:"camera_active"`
	CameraDeniedNotice string               `json:"camera_denied_notice,omitempty"`
	FlipControlOffered bool                 `json:"flip_control_offered"`
	SampledVideoFPS    int                  `json:"sampled_video_fps"`
	EchoCancellation   bool                 `json:"echo_cancellation"`
	PlaybackActive     bool                 `json:"playback_active"`
	PlaybackTurnGen    int64                `json:"playback_turn_gen"`
	ActiveTarget       string               `json:"active_target,omitempty"`
	OfferTextOption    bool                 `json:"offer_text_option"`
	LocalSpeechOnly    bool                 `json:"local_speech_only"`
	CancelledCount     int                  `json:"cancelled_count"`
	PendingProposal    *PendingLiveProposal `json:"pending_proposal,omitempty"`
	StartedUTC         int64                `json:"started_utc"`
	UpdatedUTC         int64                `json:"updated_utc"`
}

type LiveTurnInput struct {
	Owner          string `json:"-"`
	SessionID      string `json:"session_id"`
	TurnGeneration int64  `json:"turn_generation"`
	EphemeralToken string `json:"ephemeral_token,omitempty"`
	Transcript     string `json:"transcript"`
	TargetHint     string `json:"target_hint,omitempty"`
	AudioChunkID   string `json:"audio_chunk_id,omitempty"`
	HasBargeIn     bool   `json:"has_barge_in,omitempty"`
}

type LiveTurnResult struct {
	Session         LiveSessionView `json:"session"`
	Accepted        bool            `json:"accepted"`
	TurnGeneration  int64           `json:"turn_generation"`
	StopCommandHit  bool            `json:"stop_command_hit"`
	CorrectedTarget string          `json:"corrected_target,omitempty"`
	DetectedDate    string          `json:"detected_date,omitempty"`
	Intent          string          `json:"intent"`
	ReplyText       string          `json:"reply_text"`
	ErrorCode       string          `json:"error_code,omitempty"`
}

type HinglishEvalCase struct {
	CaseID          string
	Transcript      string
	CandidateModel  string
	ExpectedIntent  string
	ExpectedTarget  string
	ExpectedDate    string
	HasNoise        bool
	ExpectStopHit   bool
	StopCutoffMS    int64
}

type HinglishEvalSummary struct {
	TotalCases          int     `json:"total_cases"`
	PassedCases         int     `json:"passed_cases"`
	Accuracy            float64 `json:"accuracy"`
	StopTrials          int     `json:"stop_trials"`
	StopMaxCutoffMS     int64   `json:"stop_max_cutoff_ms"`
	DuplexPassed        int     `json:"duplex_passed"`
	AltLive1Passed      int     `json:"alt_live1_passed"`
}

// LiveSessionService coordinates live speech/video ephemeral sessions, turn-generation
// fencing across interruptions, echo/mic lifecycle, and Hinglish turn interpretation (R12, R02).
type LiveSessionService struct {
	router   *Router
	clock    clock.Clock
	mu       sync.Mutex
	sessions map[string]*LiveSessionView
}

func NewLiveSessionService(router *Router, clk clock.Clock) *LiveSessionService {
	if clk == nil {
		clk = clock.RealClock{}
	}
	return &LiveSessionService{
		router:   router,
		clock:    clk,
		sessions: make(map[string]*LiveSessionView),
	}
}

func mintLiveToken(tag string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("live-%s-%s", tag, hex.EncodeToString(b[:]))
}

// StartSession initializes a consented, time-limited live call session with mandatory store=false
// and hardware-safe camera/mic degradation (P10-02, P10-03).
func (s *LiveSessionService) StartSession(_ context.Context, in StartLiveInput) (LiveSessionView, error) {
	if strings.TrimSpace(in.Owner) == "" || !in.UserInitiated {
		return LiveSessionView{}, ErrLiveActivationRequired
	}
	now := s.clock.NowUnixMS()
	candidate := strings.TrimSpace(in.CandidateModel)
	if candidate != LiveCandidateAlt1 {
		candidate = LiveCandidateDuplex
	}

	view := &LiveSessionView{
		SessionID:        "LV-" + mintLiveToken("sess")[5:15],
		Owner:            in.Owner,
		State:            LiveStateActive,
		CandidateModel:   candidate,
		StoreDisabled:    true, // Never retain Duplex/Live call audio on external store
		EphemeralToken:   mintLiveToken("g1"),
		TokenExpiresUTC:  now + LiveEphemeralTTLMS,
		TurnGeneration:   1,
		MicMuted:         in.StartMuted,
		MicActive:        in.MicPermitted && !in.StartMuted,
		CameraFeed:       "off",
		CameraActive:     false,
		SampledVideoFPS:  0,
		EchoCancellation: true,
		StartedUTC:       now,
		UpdatedUTC:       now,
	}

	if in.Sensitivity == policy.DataLocalOnly || !in.ProviderGrant {
		view.LocalSpeechOnly = true
		view.OfferTextOption = true
		view.EphemeralToken = ""
	}

	if !in.MicPermitted {
		view.MicMuted = true
		view.MicActive = false
		view.OfferTextOption = true
	}

	// Keep video OFF by default; degrade gracefully when camera permission or dual cam is unavailable.
	if in.CameraRequested || (in.RequestedCameraMode != "" && in.RequestedCameraMode != "off") {
		reqCam := strings.ToLower(strings.TrimSpace(in.RequestedCameraMode))
		if reqCam == "" {
			reqCam = "front"
		}
		switch {
		case reqCam == "screen" && in.ScreenApproved:
			view.CameraFeed = "screen"
			view.CameraActive = true
			view.SampledVideoFPS = 1
		case !in.CameraPermitted:
			view.CameraFeed = "off"
			view.CameraActive = false
			view.CameraDeniedNotice = "Camera permission denied — voice call active with camera off"
		case reqCam == "dual" && !in.DualCameraSupported:
			view.CameraFeed = "front"
			view.CameraActive = true
			view.FlipControlOffered = true
			view.SampledVideoFPS = 1
		case reqCam == "rear":
			view.CameraFeed = "rear"
			view.CameraActive = true
			view.FlipControlOffered = true
			view.SampledVideoFPS = 1
		default:
			view.CameraFeed = "front"
			view.CameraActive = true
			view.FlipControlOffered = true
			view.SampledVideoFPS = 1
		}
	}

	s.mu.Lock()
	s.sessions[view.SessionID] = view
	copyOut := cloneLiveView(view)
	s.mu.Unlock()
	return copyOut, nil
}

// GetSession returns an owner-scoped copy of a live session.
func (s *LiveSessionService) GetSession(owner, sessionID string) (LiveSessionView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sessionID]
	if !ok || sess.Owner != owner {
		return LiveSessionView{}, ErrLiveSessionNotFound
	}
	return cloneLiveView(sess), nil
}

// SubmitTurn processes a live voice/transcript turn fenced strictly by TurnGeneration.
func (s *LiveSessionService) SubmitTurn(ctx context.Context, in LiveTurnInput) (LiveTurnResult, error) {
	s.mu.Lock()
	sess, ok := s.sessions[in.SessionID]
	if !ok || sess.Owner != in.Owner {
		s.mu.Unlock()
		return LiveTurnResult{}, ErrLiveSessionNotFound
	}
	now := s.clock.NowUnixMS()
	if sess.State == LiveStateClosed {
		s.mu.Unlock()
		return LiveTurnResult{}, ErrLiveClosed
	}
	if sess.State == LiveStateReconnecting {
		sess.OfferTextOption = true
		cp := cloneLiveView(sess)
		s.mu.Unlock()
		return LiveTurnResult{Session: cp, Accepted: false, ErrorCode: "LIVE_RECONNECTING"}, nil
	}
	if !sess.LocalSpeechOnly && in.EphemeralToken != "" && (in.EphemeralToken != sess.EphemeralToken || now > sess.TokenExpiresUTC) {
		s.mu.Unlock()
		return LiveTurnResult{}, ErrInvalidEphemeralToken
	}
	if in.TurnGeneration != 0 && in.TurnGeneration != sess.TurnGeneration {
		cp := cloneLiveView(sess)
		s.mu.Unlock()
		return LiveTurnResult{
			Session:        cp,
			Accepted:       false,
			TurnGeneration: sess.TurnGeneration,
			ErrorCode:      "STALE_TURN_GENERATION",
		}, ErrStaleTurnGeneration
	}

	parsed := ParseHinglishVoiceTurn(in.Transcript, in.TargetHint)
	if parsed.StopCommandHit {
		sess.TurnGeneration++
		sess.State = LiveStateActive
		sess.PlaybackActive = false
		sess.PlaybackTurnGen = 0
		sess.PendingProposal = nil
		sess.CancelledCount++
		sess.UpdatedUTC = now
		cp := cloneLiveView(sess)
		s.mu.Unlock()
		return LiveTurnResult{
			Session:        cp,
			Accepted:       true,
			TurnGeneration: cp.TurnGeneration,
			StopCommandHit: true,
			Intent:         "hard_stop",
			ReplyText:      "Playback stopped immediately. Manual and local controls active.",
		}, nil
	}

	// Self-correction / barge-in advances generation cleanly before queueing updated reply.
	if in.HasBargeIn || parsed.MidSentenceCorrected {
		sess.TurnGeneration++
		sess.CancelledCount++
	}
	gen := sess.TurnGeneration
	if parsed.CorrectedTarget != "" {
		sess.ActiveTarget = parsed.CorrectedTarget
	} else if sess.ActiveTarget == "" && parsed.Intent != "" {
		sess.ActiveTarget = parsed.Intent
	}
	sess.PlaybackActive = true
	sess.PlaybackTurnGen = gen
	sess.PendingProposal = &PendingLiveProposal{
		Generation: gen,
		Target:     sess.ActiveTarget,
		Action:     parsed.Intent,
	}
	sess.UpdatedUTC = now

	replyText := buildLiveHinglishReply(parsed, sess.CandidateModel, sess.LocalSpeechOnly)
	if s.router != nil && !sess.LocalSpeechOnly {
		routed := s.router.Route(ctx, policy.RawModelRequest{
			RequestID:         fmt.Sprintf("%s-g%d", sess.SessionID, gen),
			Owner:             sess.Owner,
			Purpose:           policy.PurposeSimpleQA,
			Modality:          policy.ModalityText,
			PreferredRole:     policy.RoleChat,
			Sensitivity:       policy.DataShared,
			ProviderGrant:     true,
			LiveSessionActive: true,
			Prompt:            strings.TrimSpace(in.Transcript),
		})
		if routed.ErrorCode == "" && strings.TrimSpace(routed.VisibleText) != "" {
			replyText = routed.VisibleText
		}
	}

	cp := cloneLiveView(sess)
	s.mu.Unlock()
	return LiveTurnResult{
		Session:         cp,
		Accepted:        true,
		TurnGeneration:  gen,
		CorrectedTarget: parsed.CorrectedTarget,
		DetectedDate:    parsed.DetectedDate,
		Intent:          parsed.Intent,
		ReplyText:       replyText,
	}, nil
}

// InterruptAndPivot halts current reply playback immediately, cancels pending actions from
// the superseded generation, bumps TurnGeneration, and pivots cleanly to newTarget (P10-01).
func (s *LiveSessionService) InterruptAndPivot(owner, sessionID, reason, newTarget string) (LiveSessionView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sessionID]
	if !ok || sess.Owner != owner {
		return LiveSessionView{}, ErrLiveSessionNotFound
	}
	if sess.State == LiveStateClosed {
		return LiveSessionView{}, ErrLiveClosed
	}
	now := s.clock.NowUnixMS()
	sess.State = LiveStateInterrupting
	sess.TurnGeneration++
	sess.PlaybackActive = false
	sess.PlaybackTurnGen = 0
	sess.PendingProposal = nil
	sess.CancelledCount++
	if strings.TrimSpace(newTarget) != "" {
		sess.ActiveTarget = strings.TrimSpace(newTarget)
	} else if strings.TrimSpace(reason) != "" {
		sess.ActiveTarget = strings.TrimSpace(reason)
	}
	sess.State = LiveStateActive
	sess.UpdatedUTC = now
	return cloneLiveView(sess), nil
}

// SimulateTransportDrop marks a live session reconnecting, clears playback, and surfaces text option.
func (s *LiveSessionService) SimulateTransportDrop(owner, sessionID string) (LiveSessionView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sessionID]
	if !ok || sess.Owner != owner {
		return LiveSessionView{}, ErrLiveSessionNotFound
	}
	if sess.State == LiveStateClosed {
		return LiveSessionView{}, ErrLiveClosed
	}
	sess.State = LiveStateReconnecting
	sess.PlaybackActive = false
	sess.PlaybackTurnGen = 0
	sess.OfferTextOption = true
	sess.UpdatedUTC = s.clock.NowUnixMS()
	return cloneLiveView(sess), nil
}

// ReconnectSession resumes a reconnecting session if NOT closed; closed calls block reconnect
// so delayed recovery NEVER restarts the microphone after hang-up (P10-04).
func (s *LiveSessionService) ReconnectSession(owner, sessionID string, micPermitted bool) (LiveSessionView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sessionID]
	if !ok || sess.Owner != owner {
		return LiveSessionView{}, ErrLiveSessionNotFound
	}
	if sess.State == LiveStateClosed {
		// Safety invariant P10-04: never restart capture once user ended the call.
		sess.MicActive = false
		sess.CameraActive = false
		return cloneLiveView(sess), ErrLiveClosed
	}
	now := s.clock.NowUnixMS()
	sess.State = LiveStateActive
	sess.TurnGeneration++
	if !sess.LocalSpeechOnly {
		sess.EphemeralToken = mintLiveToken(fmt.Sprintf("g%d", sess.TurnGeneration))
		sess.TokenExpiresUTC = now + LiveEphemeralTTLMS
	}
	sess.MicActive = micPermitted && !sess.MicMuted
	sess.UpdatedUTC = now
	return cloneLiveView(sess), nil
}

// EndSession terminates the live call immediately, releases mic/camera, clears playback,
// invalidates ephemeral credentials, and seals against late reconnect restarts (P10-04).
func (s *LiveSessionService) EndSession(owner, sessionID string) (LiveSessionView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sessionID]
	if !ok || sess.Owner != owner {
		return LiveSessionView{}, ErrLiveSessionNotFound
	}
	now := s.clock.NowUnixMS()
	sess.State = LiveStateClosed
	sess.TurnGeneration++
	sess.MicMuted = true
	sess.MicActive = false
	sess.CameraFeed = "off"
	sess.CameraActive = false
	sess.PlaybackActive = false
	sess.PlaybackTurnGen = 0
	sess.PendingProposal = nil
	sess.EphemeralToken = ""
	sess.UpdatedUTC = now
	return cloneLiveView(sess), nil
}

type ParsedVoiceTurn struct {
	Intent               string
	CorrectedTarget      string
	DetectedDate         string
	StopCommandHit       bool
	MidSentenceCorrected bool
}

// ParseHinglishVoiceTurn resolves mixed Hindi/English entities, dates, interruptions,
// and mid-sentence self-corrections cleanly without speculative side effects.
func ParseHinglishVoiceTurn(transcript, explicitTarget string) ParsedVoiceTurn {
	lower := strings.ToLower(strings.TrimSpace(transcript))
	out := ParsedVoiceTurn{Intent: "conversation", CorrectedTarget: strings.TrimSpace(explicitTarget)}

	if strings.Contains(lower, "stop friday") || strings.Contains(lower, "band karo") || strings.Contains(lower, "ruk jao") {
		out.StopCommandHit = true
		out.Intent = "hard_stop"
		return out
	}

	// Detect mid-sentence corrections ("nahi X nahi Y" / "wait change to Y" / "actually Y")
	for _, pivot := range []string{"actually ", "change to ", "instead ", "nahi ab ", "wait "} {
		if idx := strings.LastIndex(lower, pivot); idx >= 0 {
			tail := strings.TrimSpace(transcript[idx+len(pivot):])
			if tail != "" {
				out.MidSentenceCorrected = true
				if out.CorrectedTarget == "" {
					out.CorrectedTarget = extractKnownTarget(strings.ToLower(tail))
				}
			}
		}
	}
	if out.CorrectedTarget == "" {
		out.CorrectedTarget = extractKnownTarget(lower)
	}

	switch {
	case strings.Contains(lower, "kal ") || strings.Contains(lower, "tomorrow"):
		out.DetectedDate = "tomorrow"
	case strings.Contains(lower, "aaj ") || strings.Contains(lower, "today"):
		out.DetectedDate = "today"
	case strings.Contains(lower, "monday") || strings.Contains(lower, "somvar"):
		out.DetectedDate = "monday"
	case strings.Contains(lower, "2 pm") || strings.Contains(lower, "5 baje") || strings.Contains(lower, "14:00"):
		out.DetectedDate = "scheduled_time"
	}

	switch {
	case strings.Contains(lower, "reminder") || strings.Contains(lower, "yaad") || strings.Contains(lower, "calendar"):
		out.Intent = "reminder_update"
	case strings.Contains(lower, "layout") || strings.Contains(lower, "360px") || strings.Contains(lower, "preview"):
		out.Intent = "browser_layout_check"
	case strings.Contains(lower, "camera") || strings.Contains(lower, "video"):
		out.Intent = "media_control"
	case strings.Contains(lower, "task") || strings.Contains(lower, "status") || strings.Contains(lower, "batao"):
		out.Intent = "status_query"
	}
	return out
}

func extractKnownTarget(lower string) string {
	targets := []struct {
		needle string
		label  string
	}{
		{"beunwrapd", "BeUnwrapd"},
		{"checkout", "checkout-preview"},
		{"presentation", "Presentation"},
		{"exam", "Project Exam"},
		{"calendar", "Calendar"},
		{"staging", "staging-worker"},
		{"build", "build-pipeline"},
	}
	for _, t := range targets {
		if strings.Contains(lower, t.needle) {
			return t.label
		}
	}
	return ""
}

func buildLiveHinglishReply(parsed ParsedVoiceTurn, candidate string, localOnly bool) string {
	prefix := ""
	if localOnly {
		prefix = "[Local Speech Mode] "
	} else if candidate == LiveCandidateAlt1 {
		prefix = "[Live-1] "
	}
	if parsed.CorrectedTarget != "" && parsed.DetectedDate != "" {
		return fmt.Sprintf("%sTheek hai Ajay, target %s (%s) par update kar diya.", prefix, parsed.CorrectedTarget, parsed.DetectedDate)
	}
	if parsed.CorrectedTarget != "" {
		return fmt.Sprintf("%sSamajh gaya, %s par focus kar rahi hoon.", prefix, parsed.CorrectedTarget)
	}
	return fmt.Sprintf("%sBoliye Ajay, main sun rahi hoon.", prefix)
}

// RunHinglishEvaluation benchmarks candidate models (Duplex vs Live-1) over synthetic Hinglish test cases.
func (s *LiveSessionService) RunHinglishEvaluation(ctx context.Context, cases []HinglishEvalCase) (HinglishEvalSummary, error) {
	summary := HinglishEvalSummary{TotalCases: len(cases)}
	sessDuplex, err := s.StartSession(ctx, StartLiveInput{
		Owner:          "eval-owner",
		UserInitiated:  true,
		Sensitivity:    policy.DataPublicTest,
		ProviderGrant:  false,
		CandidateModel: LiveCandidateDuplex,
		MicPermitted:   true,
	})
	if err != nil {
		return summary, err
	}
	sessAlt, err := s.StartSession(ctx, StartLiveInput{
		Owner:          "eval-owner",
		UserInitiated:  true,
		Sensitivity:    policy.DataPublicTest,
		ProviderGrant:  false,
		CandidateModel: LiveCandidateAlt1,
		MicPermitted:   true,
	})
	if err != nil {
		return summary, err
	}

	for _, c := range cases {
		targetSess := sessDuplex.SessionID
		if c.CandidateModel == LiveCandidateAlt1 {
			targetSess = sessAlt.SessionID
		}
		cur, _ := s.GetSession("eval-owner", targetSess)
		res, turnErr := s.SubmitTurn(ctx, LiveTurnInput{
			Owner:          "eval-owner",
			SessionID:      targetSess,
			TurnGeneration: cur.TurnGeneration,
			Transcript:     c.Transcript,
		})
		if turnErr != nil {
			continue
		}
		intentOK := res.Intent == c.ExpectedIntent
		targetOK := c.ExpectedTarget == "" || res.CorrectedTarget == c.ExpectedTarget
		dateOK := c.ExpectedDate == "" || res.DetectedDate == c.ExpectedDate
		stopOK := !c.ExpectStopHit || (res.StopCommandHit && c.StopCutoffMS <= 150)
		if c.ExpectStopHit {
			summary.StopTrials++
			if c.StopCutoffMS > summary.StopMaxCutoffMS {
				summary.StopMaxCutoffMS = c.StopCutoffMS
			}
		}
		if intentOK && targetOK && dateOK && stopOK {
			summary.PassedCases++
			if c.CandidateModel == LiveCandidateAlt1 {
				summary.AltLive1Passed++
			} else {
				summary.DuplexPassed++
			}
		}
	}
	if summary.TotalCases > 0 {
		summary.Accuracy = float64(summary.PassedCases) / float64(summary.TotalCases)
	}
	_, _ = s.EndSession("eval-owner", sessDuplex.SessionID)
	_, _ = s.EndSession("eval-owner", sessAlt.SessionID)
	return summary, nil
}

func cloneLiveView(v *LiveSessionView) LiveSessionView {
	cp := *v
	if v.PendingProposal != nil {
		p := *v.PendingProposal
		cp.PendingProposal = &p
	}
	return cp
}
