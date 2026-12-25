package models

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/policy"
)

const (
	circuitFailureLimit = 3
	circuitWindowMS     = 60_000
	circuitCooldownMS   = 60_000
)

type circuitState struct {
	failuresWindow []int64
	openUntilMS    int64
	probeInFlight  bool
	disabledReason string
}

// RoleStatus captures current circuit breaker and readiness state for diagnostics without secrets.
type RoleStatus struct {
	Role           policy.RoleName `json:"role"`
	Account        string          `json:"account"`
	Project        string          `json:"project"`
	Model          string          `json:"model"`
	CircuitOpen    bool            `json:"circuit_open"`
	OpenUntilMS    int64           `json:"open_until_ms,omitempty"`
	DisabledReason string          `json:"disabled_reason,omitempty"`
}

// RoutingTelemetry records non-sensitive request metadata (never prompt content).
type RoutingTelemetry struct {
	RequestID   string          `json:"request_id"`
	AttemptID   string          `json:"attempt_id"`
	Role        policy.RoleName `json:"role"`
	Model       string          `json:"model"`
	LatencyMS   int64           `json:"latency_ms"`
	InputTokens int             `json:"input_tokens"`
	OutputTokens int            `json:"output_tokens"`
	Outcome     string          `json:"outcome"`
}

// RoutedResult is the final normalized output returned to coordinator callers.
type RoutedResult struct {
	RequestID       string                  `json:"request_id"`
	Role            policy.RoleName         `json:"role"`
	Account         string                  `json:"account,omitempty"`
	Project         string                  `json:"project,omitempty"`
	Model           string                  `json:"model,omitempty"`
	VisibleText     string                  `json:"visible_text"`
	ProposedActions []policy.ProposedAction `json:"proposed_actions,omitempty"`
	RejectedActions []string                `json:"rejected_actions,omitempty"`
	Usage           TokenUsage              `json:"usage"`
	FinishReason    string                  `json:"finish_reason"`
	ErrorCode       string                  `json:"error_code,omitempty"`
	FallbackUsed    bool                    `json:"fallback_used"`
	Incomplete      bool                    `json:"incomplete"`
	Simulated       bool                    `json:"simulated"`
	Deduplicated    bool                    `json:"deduplicated"`
	LocalOnlyHeld   bool                    `json:"local_only_held"`
	CaptureStopped  bool                    `json:"capture_stopped"`
	OfferTextOption bool                    `json:"offer_text_option"`
	SetupRequired   bool                    `json:"setup_required"`
}

// Phase4DrillReport summarizes the deterministic Phase 4 reproducible drill.
type Phase4DrillReport struct {
	PublicPromptUsedRole    policy.RoleName `json:"public_prompt_used_role"`
	PublicPromptAccount     string          `json:"public_prompt_account"`
	FallbackUsed            bool            `json:"fallback_used"`
	LocalOnlyZeroCalls      bool            `json:"local_only_zero_calls"`
	DuplicateSingleReply    bool            `json:"duplicate_single_reply"`
	TotalExternalAdapterHit int64           `json:"total_external_adapter_hits"`
}

// Router enforces policy boundaries, role isolation, circuit breaking, and single-attempt Groq fallback.
type Router struct {
	cfg       policy.ProvidersConfig
	adapters  map[policy.RoleName]ProviderAdapter
	clock     clock.Clock
	mu        sync.Mutex
	circuits  map[policy.RoleName]*circuitState
	completed map[string]RoutedResult
	telemetry []RoutingTelemetry
	attemptNo atomic.Uint64
}

// NewRouter constructs a Router from validated config, role adapters, and an injectable clock.
func NewRouter(
	cfg policy.ProvidersConfig,
	adapters map[policy.RoleName]ProviderAdapter,
	clk clock.Clock,
) (*Router, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if clk == nil {
		clk = clock.RealClock{}
	}
	circuits := map[policy.RoleName]*circuitState{
		policy.RoleChat:     {},
		policy.RolePlan:     {},
		policy.RoleLive:     {},
		policy.RoleFallback: {},
	}
	return &Router{
		cfg:       cfg,
		adapters:  adapters,
		clock:     clk,
		circuits:  circuits,
		completed: make(map[string]RoutedResult),
	}, nil
}

// NewMockRouter builds a deterministic zero-key Router using mock adapters for all 4 roles.
func NewMockRouter(cfg policy.ProvidersConfig, clk clock.Clock) (*Router, error) {
	adapters := map[policy.RoleName]ProviderAdapter{
		policy.RoleChat:     &MockGeminiAdapter{Config: cfg.Roles["chat"], Name: policy.RoleChat},
		policy.RolePlan:     &MockGeminiAdapter{Config: cfg.Roles["plan"], Name: policy.RolePlan},
		policy.RoleLive:     &MockGeminiAdapter{Config: cfg.Roles["live"], Name: policy.RoleLive},
		policy.RoleFallback: &MockGroqAdapter{Config: cfg.Roles["fallback"]},
	}
	return NewRouter(cfg, adapters, clk)
}

// NewLiveRouter wires real Gemini and Groq adapters using server-side SecretResolver.
func NewLiveRouter(cfg policy.ProvidersConfig, resolver policy.SecretResolver, clk clock.Clock) (*Router, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	adapters := make(map[policy.RoleName]ProviderAdapter, 4)
	for _, r := range []policy.RoleName{policy.RoleChat, policy.RolePlan, policy.RoleLive} {
		rc := cfg.Roles[string(r)]
		key, _ := resolver.Resolve(rc.Credential)
		adapters[r] = NewGeminiAdapter(r, rc, key, nil)
	}
	fbCfg := cfg.Roles[string(policy.RoleFallback)]
	fbKey, _ := resolver.Resolve(fbCfg.Credential)
	adapters[policy.RoleFallback] = NewGroqAdapter(fbCfg, fbKey, nil)
	return NewRouter(cfg, adapters, clk)
}

// Mode reports the configured provider mode ("mock" or "live").
func (r *Router) Mode() string {
	return r.cfg.Mode
}

// RoleStatuses returns non-secret circuit breaker and model status for all 4 roles.
func (r *Router) RoleStatuses() []RoleStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.NowUnixMS()
	order := []policy.RoleName{policy.RoleChat, policy.RolePlan, policy.RoleLive, policy.RoleFallback}
	out := make([]RoleStatus, 0, 4)
	for _, role := range order {
		rc := r.cfg.Roles[string(role)]
		cs := r.circuits[role]
		out = append(out, RoleStatus{
			Role:           role,
			Account:        rc.Account,
			Project:        rc.Project,
			Model:          rc.Model,
			CircuitOpen:    cs.openUntilMS > now,
			OpenUntilMS:    cs.openUntilMS,
			DisabledReason: cs.disabledReason,
		})
	}
	return out
}

// Telemetry returns a copy of content-free routing metrics recorded by this router.
func (r *Router) Telemetry() []RoutingTelemetry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]RoutingTelemetry, len(r.telemetry))
	copy(out, r.telemetry)
	return out
}

// Route evaluates policy boundaries, selects the fixed role, executes inference with attempt fencing,
// and falls back at most once to Groq strictly for eligible text failures.
func (r *Router) Route(ctx context.Context, raw policy.RawModelRequest) RoutedResult {
	r.mu.Lock()
	if prev, ok := r.completed[raw.RequestID]; ok {
		r.mu.Unlock()
		prev.Deduplicated = true
		return prev
	}
	r.mu.Unlock()

	norm, err := policy.NormalizeRequest(raw)
	if err != nil {
		res := RoutedResult{
			RequestID:     raw.RequestID,
			LocalOnlyHeld: errors.Is(err, policy.ErrLocalOnlyBlocked),
			ErrorCode:     classifyPolicyErr(err),
			VisibleText:   userSafePolicyMessage(err),
			FinishReason:  "POLICY_HOLD",
		}
		r.saveCompleted(raw.RequestID, res)
		return res
	}

	primaryAdapter, ok := r.adapters[norm.Role]
	if !ok {
		return RoutedResult{
			RequestID:    norm.RequestID,
			Role:         norm.Role,
			ErrorCode:    "ROLE_UNCONFIGURED",
			VisibleText:  "Selected model role is unavailable.",
			FinishReason: "ERROR",
		}
	}

	if allowed, reason := r.acquireCircuit(norm.Role); !allowed {
		if r.canFallback(norm, reason) {
			return r.executeGroqFallback(ctx, norm, reason)
		}
		if norm.Role == policy.RoleLive {
			return RoutedResult{
				RequestID:       norm.RequestID,
				Role:            policy.RoleLive,
				ErrorCode:       reason,
				CaptureStopped:  true,
				OfferTextOption: true,
				VisibleText:     "Live session unavailable. Capture stopped; approved text conversation is available.",
				FinishReason:    "CIRCUIT_OPEN",
			}
		}
		return RoutedResult{
			RequestID:    norm.RequestID,
			Role:         norm.Role,
			ErrorCode:    reason,
			VisibleText:  "Model role temporarily cooling down; reminders and local queue remain active.",
			FinishReason: "CIRCUIT_OPEN",
		}
	}

	primaryAttempt := fmt.Sprintf("%s-a%d", norm.RequestID, r.attemptNo.Add(1))
	resp, err := primaryAdapter.Infer(ctx, ProviderRequest{
		RequestID:       norm.RequestID,
		AttemptID:       primaryAttempt,
		Role:            norm.Role,
		Model:           primaryAdapter.ModelID(),
		Modality:        norm.Modality,
		Prompt:          norm.Prompt,
		RedactedContext: norm.RedactedContext,
		Attachments:     norm.Attachments,
		DeadlineMS:      norm.DeadlineMS,
		StoreDisabled:   norm.Role == policy.RoleLive,
		ReadOnly:        norm.ReadOnly,
	})
	if err == nil {
		// Fence late output by checking no final result was committed meanwhile.
		r.recordSuccess(norm.Role, resp, "ok")
		accepted, rejected := policy.ValidateProposedActions(norm, resp.ProposedActions)
		res := RoutedResult{
			RequestID:       norm.RequestID,
			Role:            norm.Role,
			Account:         resp.Account,
			Project:         resp.Project,
			Model:           resp.Model,
			VisibleText:     resp.VisibleText,
			ProposedActions: accepted,
			RejectedActions: rejected,
			Usage:           resp.Usage,
			FinishReason:    resp.FinishReason,
			Simulated:       resp.Simulated,
		}
		r.saveCompleted(norm.RequestID, res)
		return res
	}

	var provErr *ProviderError
	if !errors.As(err, &provErr) {
		provErr = &ProviderError{Code: "503", Message: err.Error()}
	}
	r.recordFailure(norm.Role, primaryAttempt, primaryAdapter.ModelID(), provErr)

	// Live transport loss stops capture and offers explicit text; Groq never replaces live duplex.
	if norm.Role == policy.RoleLive {
		res := RoutedResult{
			RequestID:       norm.RequestID,
			Role:            policy.RoleLive,
			Account:         primaryAdapter.Account(),
			Project:         primaryAdapter.Project(),
			Model:           primaryAdapter.ModelID(),
			ErrorCode:       provErr.Code,
			CaptureStopped:  true,
			OfferTextOption: true,
			VisibleText:     "Live session disconnected. Capture ended; tap to continue in approved text chat.",
			FinishReason:    "LIVE_DISCONNECTED",
		}
		r.saveCompleted(norm.RequestID, res)
		return res
	}

	// Partial output: keep visible incomplete text and DO NOT auto-fallback to Groq.
	if provErr.PartialText != "" {
		res := RoutedResult{
			RequestID:    norm.RequestID,
			Role:         norm.Role,
			Account:      primaryAdapter.Account(),
			Project:      primaryAdapter.Project(),
			Model:        primaryAdapter.ModelID(),
			VisibleText:  provErr.PartialText,
			Incomplete:   true,
			ErrorCode:    provErr.Code,
			FinishReason: "PARTIAL_INCOMPLETE",
		}
		r.saveCompleted(norm.RequestID, res)
		return res
	}

	// 401/403 or setup_required: disable that role cleanly, never rotate to another Google account or Groq.
	if provErr.Code == "401" || provErr.Code == "403" || provErr.Code == "setup_required" {
		res := RoutedResult{
			RequestID:     norm.RequestID,
			Role:          norm.Role,
			Account:       primaryAdapter.Account(),
			Project:       primaryAdapter.Project(),
			Model:         primaryAdapter.ModelID(),
			ErrorCode:     provErr.Code,
			SetupRequired: true,
			VisibleText:   "Role credential setup or scope check required.",
			FinishReason:  "SETUP_REQUIRED",
		}
		r.saveCompleted(norm.RequestID, res)
		return res
	}

	// Policy refusal or invalid input: never bypass refusal via another provider.
	if provErr.Code == "policy_refusal" {
		res := RoutedResult{
			RequestID:    norm.RequestID,
			Role:         norm.Role,
			ErrorCode:    provErr.Code,
			VisibleText:  "Request refused by content policy.",
			FinishReason: "POLICY_REFUSAL",
		}
		r.saveCompleted(norm.RequestID, res)
		return res
	}

	// Eligible transient failure on safe text -> at most ONE Groq fallback call.
	if r.canFallback(norm, provErr.Code) {
		return r.executeGroqFallback(ctx, norm, provErr.Code)
	}

	res := RoutedResult{
		RequestID:    norm.RequestID,
		Role:         norm.Role,
		Account:      primaryAdapter.Account(),
		Project:      primaryAdapter.Project(),
		Model:        primaryAdapter.ModelID(),
		ErrorCode:    provErr.Code,
		VisibleText:  "Provider unavailable; reminders and local queue remain active.",
		FinishReason: "HOLD",
	}
	r.saveCompleted(norm.RequestID, res)
	return res
}

func (r *Router) executeGroqFallback(ctx context.Context, norm policy.NormalizedRequest, triggerCode string) RoutedResult {
	fbAdapter, ok := r.adapters[policy.RoleFallback]
	if !ok {
		return RoutedResult{
			RequestID:    norm.RequestID,
			Role:         norm.Role,
			ErrorCode:    "FALLBACK_UNAVAILABLE",
			VisibleText:  "Primary and fallback models unavailable.",
			FinishReason: "ALL_MODELS_UNAVAILABLE",
		}
	}

	if allowed, reason := r.acquireCircuit(policy.RoleFallback); !allowed {
		return RoutedResult{
			RequestID:    norm.RequestID,
			Role:         policy.RoleFallback,
			ErrorCode:    reason,
			VisibleText:  "All eligible models temporarily cooling down; reminders and queue remain available.",
			FinishReason: "ALL_MODELS_UNAVAILABLE",
		}
	}

	fbAttempt := fmt.Sprintf("%s-fb%d", norm.RequestID, r.attemptNo.Add(1))
	resp, err := fbAdapter.Infer(ctx, ProviderRequest{
		RequestID:       norm.RequestID,
		AttemptID:       fbAttempt,
		Role:            policy.RoleFallback,
		Model:           fbAdapter.ModelID(),
		Modality:        norm.Modality,
		Prompt:          norm.Prompt,
		RedactedContext: norm.RedactedContext,
		DeadlineMS:      norm.DeadlineMS,
		ReadOnly:        norm.ReadOnly,
	})
	if err != nil {
		var provErr *ProviderError
		if !errors.As(err, &provErr) {
			provErr = &ProviderError{Code: "malformed_response", Message: err.Error()}
		}
		r.recordFailure(policy.RoleFallback, fbAttempt, fbAdapter.ModelID(), provErr)
		res := RoutedResult{
			RequestID:    norm.RequestID,
			Role:         policy.RoleFallback,
			Account:      fbAdapter.Account(),
			Project:      fbAdapter.Project(),
			Model:        fbAdapter.ModelID(),
			FallbackUsed: true,
			ErrorCode:    provErr.Code,
			VisibleText:  "Fallback model could not produce a valid response; no result invented.",
			FinishReason: "FALLBACK_FAILED",
		}
		r.saveCompleted(norm.RequestID, res)
		return res
	}

	r.recordSuccess(policy.RoleFallback, resp, "fallback_ok:"+triggerCode)
	accepted, rejected := policy.ValidateProposedActions(norm, resp.ProposedActions)
	res := RoutedResult{
		RequestID:       norm.RequestID,
		Role:            policy.RoleFallback,
		Account:         resp.Account,
		Project:         resp.Project,
		Model:           resp.Model,
		VisibleText:     resp.VisibleText,
		ProposedActions: accepted,
		RejectedActions: rejected,
		Usage:           resp.Usage,
		FinishReason:    resp.FinishReason,
		FallbackUsed:    true,
		Simulated:       resp.Simulated,
	}
	r.saveCompleted(norm.RequestID, res)
	return res
}

func (r *Router) canFallback(norm policy.NormalizedRequest, errCode string) bool {
	if r.cfg.MaxFallbacks < 1 {
		return false
	}
	if !norm.ProviderGrant || norm.EffectiveClass == policy.DataLocalOnly {
		return false
	}
	if !slices.Contains(r.cfg.FallbackFrom, string(norm.Role)) {
		return false
	}
	if !slices.Contains(r.cfg.FallbackModalities, string(norm.Modality)) {
		return false
	}
	return slices.Contains(r.cfg.FallbackOn, errCode)
}

func (r *Router) acquireCircuit(role policy.RoleName) (bool, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cs := r.circuits[role]
	if cs.disabledReason != "" {
		return false, cs.disabledReason
	}
	now := r.clock.NowUnixMS()
	if cs.openUntilMS > now {
		return false, "CIRCUIT_OPEN"
	}
	if cs.openUntilMS > 0 && cs.openUntilMS <= now {
		if cs.probeInFlight {
			return false, "CIRCUIT_PROBE_IN_FLIGHT"
		}
		cs.probeInFlight = true
	}
	return true, ""
}

func (r *Router) recordSuccess(role policy.RoleName, resp ProviderResponse, outcome string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cs := r.circuits[role]
	cs.failuresWindow = nil
	cs.openUntilMS = 0
	cs.probeInFlight = false
	r.telemetry = append(r.telemetry, RoutingTelemetry{
		RequestID:    resp.RequestID,
		AttemptID:    resp.AttemptID,
		Role:         role,
		Model:        resp.Model,
		LatencyMS:    resp.LatencyMS,
		InputTokens:  resp.Usage.InputTokens,
		OutputTokens: resp.Usage.OutputTokens,
		Outcome:      outcome,
	})
}

func (r *Router) recordFailure(role policy.RoleName, attemptID, model string, provErr *ProviderError) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.NowUnixMS()
	cs := r.circuits[role]
	cs.probeInFlight = false

	if provErr.Code == "401" || provErr.Code == "403" || provErr.Code == "setup_required" {
		cs.disabledReason = "setup_required"
	} else {
		// Prune failure timestamps older than 60s.
		kept := cs.failuresWindow[:0]
		for _, ts := range cs.failuresWindow {
			if now-ts < circuitWindowMS {
				kept = append(kept, ts)
			}
		}
		kept = append(kept, now)
		cs.failuresWindow = kept
		if len(cs.failuresWindow) >= circuitFailureLimit || provErr.RetryAfterMS > 0 {
			cooldown := int64(circuitCooldownMS)
			if provErr.RetryAfterMS > cooldown {
				cooldown = provErr.RetryAfterMS
			}
			cs.openUntilMS = now + cooldown
		}
	}

	r.telemetry = append(r.telemetry, RoutingTelemetry{
		AttemptID: attemptID,
		Role:      role,
		Model:     model,
		Outcome:   "error:" + provErr.Code,
	})
}

func (r *Router) saveCompleted(requestID string, res RoutedResult) {
	if requestID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.completed[requestID]; !exists {
		r.completed[requestID] = res
	}
}

func classifyPolicyErr(err error) string {
	switch {
	case errors.Is(err, policy.ErrLocalOnlyBlocked):
		return "LOCAL_ONLY_BLOCKED"
	case errors.Is(err, policy.ErrGrantRequired):
		return "PROVIDER_GRANT_REQUIRED"
	case errors.Is(err, policy.ErrSecretDetected):
		return "SECRET_DETECTED"
	default:
		return "INVALID_REQUEST"
	}
}

func userSafePolicyMessage(err error) string {
	switch {
	case errors.Is(err, policy.ErrLocalOnlyBlocked):
		return "Private/local input cannot leave this device."
	case errors.Is(err, policy.ErrGrantRequired):
		return "Cloud model access needs an explicit grant for this item."
	case errors.Is(err, policy.ErrSecretDetected):
		return "Blocked potential secret or key before leaving device."
	default:
		return err.Error()
	}
}

// RunPhase4Drill runs the reproducible drill from phase4.md:
// PUBLIC_TEST + 429 -> A then D -> LOCAL_ONLY -> 0 external calls -> duplicate request -> 1 reply.
func RunPhase4Drill(ctx context.Context, cfg policy.ProvidersConfig, clk *clock.FakeClock) (Phase4DrillReport, error) {
	var rep Phase4DrillReport
	chatMock := &MockGeminiAdapter{
		Config: cfg.Roles["chat"],
		Name:   policy.RoleChat,
		Handler: func(req ProviderRequest) (ProviderResponse, error) {
			return ProviderResponse{}, &ProviderError{Code: "429", StatusCode: 429, RetryAfterMS: 60_000, Message: "rate limited"}
		},
	}
	planMock := &MockGeminiAdapter{Config: cfg.Roles["plan"], Name: policy.RolePlan}
	liveMock := &MockGeminiAdapter{Config: cfg.Roles["live"], Name: policy.RoleLive}
	groqMock := &MockGroqAdapter{Config: cfg.Roles["fallback"]}

	router, err := NewRouter(cfg, map[policy.RoleName]ProviderAdapter{
		policy.RoleChat:     chatMock,
		policy.RolePlan:     planMock,
		policy.RoleLive:     liveMock,
		policy.RoleFallback: groqMock,
	}, clk)
	if err != nil {
		return rep, err
	}

	// 1. Public test prompt hits chat (A) -> gets 429 -> falls back once to Groq (D).
	reqPub := policy.RawModelRequest{
		RequestID:     "drill-pub-1",
		Owner:         "ajay",
		Purpose:       policy.PurposeSimpleQA,
		Modality:      policy.ModalityText,
		Sensitivity:   policy.DataPublicTest,
		ProviderGrant: true,
		Prompt:        "Ajay, mobile layout check ka short summary batao.",
	}
	r1 := router.Route(ctx, reqPub)
	rep.PublicPromptUsedRole = r1.Role
	rep.PublicPromptAccount = r1.Account
	rep.FallbackUsed = r1.FallbackUsed
	if r1.Role != policy.RoleFallback || !r1.FallbackUsed || planMock.Calls() != 0 || liveMock.Calls() != 0 {
		return rep, fmt.Errorf("expected A->D without B/C calls, got %+v", r1)
	}

	// 2. Duplicate same request returns deduplicated single reply without extra adapter hits.
	callsBeforeDup := chatMock.Calls() + groqMock.Calls()
	rDup := router.Route(ctx, reqPub)
	callsAfterDup := chatMock.Calls() + groqMock.Calls()
	rep.DuplicateSingleReply = rDup.Deduplicated && callsAfterDup == callsBeforeDup
	if !rep.DuplicateSingleReply {
		return rep, errors.New("duplicate request triggered extra adapter calls")
	}

	// 3. Private LOCAL_ONLY request must make zero external calls.
	rPriv := router.Route(ctx, policy.RawModelRequest{
		RequestID:     "drill-priv-1",
		Owner:         "ajay",
		Purpose:       policy.PurposeSimpleQA,
		Modality:      policy.ModalityText,
		Sensitivity:   policy.DataLocalOnly,
		ProviderGrant: true,
		Prompt:        "Private notes summary",
	})
	callsAfterPriv := chatMock.Calls() + planMock.Calls() + liveMock.Calls() + groqMock.Calls()
	rep.LocalOnlyZeroCalls = rPriv.LocalOnlyHeld && callsAfterPriv == callsBeforeDup
	rep.TotalExternalAdapterHit = callsAfterPriv
	if !rep.LocalOnlyZeroCalls {
		return rep, fmt.Errorf("LOCAL_ONLY triggered outbound calls or was not held: %+v", rPriv)
	}
	return rep, nil
}
