package models_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/models"
	"github.com/ajay/friday/internal/policy"
)

func loadTestConfig(t *testing.T) policy.ProvidersConfig {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "providers.mock.json"))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	cfg, err := policy.LoadAndValidateConfig(raw)
	if err != nil {
		t.Fatalf("validate config: %v", err)
	}
	return cfg
}

func TestP04_01_ChatAndPlanRolesSelectDistinctAccountsAndProjects(t *testing.T) {
	ctx := context.Background()
	cfg := loadTestConfig(t)
	clk := clock.NewFakeClock(1_000)

	chatMock := &models.MockGeminiAdapter{Config: cfg.Roles["chat"], Name: policy.RoleChat}
	planMock := &models.MockGeminiAdapter{Config: cfg.Roles["plan"], Name: policy.RolePlan}
	liveMock := &models.MockGeminiAdapter{Config: cfg.Roles["live"], Name: policy.RoleLive}
	groqMock := &models.MockGroqAdapter{Config: cfg.Roles["fallback"]}

	router, err := models.NewRouter(cfg, map[policy.RoleName]models.ProviderAdapter{
		policy.RoleChat:     chatMock,
		policy.RolePlan:     planMock,
		policy.RoleLive:     liveMock,
		policy.RoleFallback: groqMock,
	}, clk)
	if err != nil {
		t.Fatalf("new router: %v", err)
	}

	rChat := router.Route(ctx, policy.RawModelRequest{
		RequestID:     "p04-01-chat",
		Owner:         "ajay",
		Purpose:       policy.PurposeSimpleQA,
		Modality:      policy.ModalityText,
		Sensitivity:   policy.DataPublicTest,
		ProviderGrant: true,
		Prompt:        "Aaj ka weather summary chhote mein do.",
	})
	if rChat.Role != policy.RoleChat || rChat.Account != "google-A" || rChat.Project != "friday-chat-A" {
		t.Fatalf("expected google-A chat role, got %+v", rChat)
	}

	rPlan := router.Route(ctx, policy.RawModelRequest{
		RequestID:     "p04-01-plan",
		Owner:         "ajay",
		Purpose:       policy.PurposeComplexPlan,
		Modality:      policy.ModalityText,
		Sensitivity:   policy.DataPublicTest,
		ProviderGrant: true,
		Prompt:        "Plan staging layout verification and patch steps.",
	})
	if rPlan.Role != policy.RolePlan || rPlan.Account != "google-B" || rPlan.Project != "friday-plan-B" {
		t.Fatalf("expected google-B plan role, got %+v", rPlan)
	}
	if chatMock.Calls() != 1 || planMock.Calls() != 1 || liveMock.Calls() != 0 || groqMock.Calls() != 0 {
		t.Fatalf("unexpected call counts chat=%d plan=%d live=%d groq=%d", chatMock.Calls(), planMock.Calls(), liveMock.Calls(), groqMock.Calls())
	}
}

func TestP04_02_RateLimitBeforeFirstTokenFallsBackOnceToGroqWithoutOtherGoogleCalls(t *testing.T) {
	ctx := context.Background()
	cfg := loadTestConfig(t)
	clk := clock.NewFakeClock(1_000)

	rep, err := models.RunPhase4Drill(ctx, cfg, clk)
	if err != nil {
		t.Fatalf("phase 4 drill failed: %v", err)
	}
	if rep.PublicPromptUsedRole != policy.RoleFallback || rep.PublicPromptAccount != "groq-D" || !rep.FallbackUsed || !rep.DuplicateSingleReply {
		t.Fatalf("unexpected drill output: %+v", rep)
	}
}

func TestP04_03_LocalOnlyPrivateScreenMakesZeroOutboundProviderRequests(t *testing.T) {
	ctx := context.Background()
	cfg := loadTestConfig(t)
	clk := clock.NewFakeClock(1_000)

	chatMock := &models.MockGeminiAdapter{
		Config: cfg.Roles["chat"],
		Name:   policy.RoleChat,
		Handler: func(req models.ProviderRequest) (models.ProviderResponse, error) {
			return models.ProviderResponse{}, &models.ProviderError{Code: "503", Message: "outage"}
		},
	}
	planMock := &models.MockGeminiAdapter{Config: cfg.Roles["plan"], Name: policy.RolePlan}
	liveMock := &models.MockGeminiAdapter{Config: cfg.Roles["live"], Name: policy.RoleLive}
	groqMock := &models.MockGroqAdapter{Config: cfg.Roles["fallback"]}

	router, _ := models.NewRouter(cfg, map[policy.RoleName]models.ProviderAdapter{
		policy.RoleChat:     chatMock,
		policy.RolePlan:     planMock,
		policy.RoleLive:     liveMock,
		policy.RoleFallback: groqMock,
	}, clk)

	res := router.Route(ctx, policy.RawModelRequest{
		RequestID:     "p04-03-private",
		Owner:         "ajay",
		Purpose:       policy.PurposeSimpleQA,
		Modality:      policy.ModalityText,
		Sensitivity:   policy.DataLocalOnly,
		ProviderGrant: true,
		Prompt:        "Read my private screen notes",
	})
	if !res.LocalOnlyHeld || res.ErrorCode != "LOCAL_ONLY_BLOCKED" {
		t.Fatalf("expected LOCAL_ONLY_BLOCKED, got %+v", res)
	}
	if chatMock.Calls() != 0 || planMock.Calls() != 0 || liveMock.Calls() != 0 || groqMock.Calls() != 0 {
		t.Fatalf("expected zero outbound provider requests on LOCAL_ONLY")
	}
}

func TestP04_04_LiveTransportDropEndsCaptureAndOffersTextWithoutGroqFallback(t *testing.T) {
	ctx := context.Background()
	cfg := loadTestConfig(t)
	clk := clock.NewFakeClock(1_000)

	liveMock := &models.MockGeminiAdapter{
		Config: cfg.Roles["live"],
		Name:   policy.RoleLive,
		Handler: func(req models.ProviderRequest) (models.ProviderResponse, error) {
			if !req.StoreDisabled {
				t.Fatal("expected store=false on live request")
			}
			return models.ProviderResponse{}, &models.ProviderError{
				Code:    "transport_dropped",
				Message: "websocket closed",
			}
		},
	}
	groqMock := &models.MockGroqAdapter{Config: cfg.Roles["fallback"]}
	router, _ := models.NewRouter(cfg, map[policy.RoleName]models.ProviderAdapter{
		policy.RoleChat:     &models.MockGeminiAdapter{Config: cfg.Roles["chat"], Name: policy.RoleChat},
		policy.RolePlan:     &models.MockGeminiAdapter{Config: cfg.Roles["plan"], Name: policy.RolePlan},
		policy.RoleLive:     liveMock,
		policy.RoleFallback: groqMock,
	}, clk)

	res := router.Route(ctx, policy.RawModelRequest{
		RequestID:         "p04-04-live",
		Owner:             "ajay",
		Purpose:           policy.PurposeLiveSession,
		Modality:          policy.ModalityLiveMedia,
		Sensitivity:       policy.DataPublicTest,
		ProviderGrant:     true,
		LiveSessionActive: true,
		LiveMediaEnabled:  true, // enabled only in this fake transport test
		Prompt:            "Live call check",
	})
	if !res.CaptureStopped || !res.OfferTextOption || res.FinishReason != "LIVE_DISCONNECTED" {
		t.Fatalf("expected capture stopped + text option on live drop, got %+v", res)
	}
	if groqMock.Calls() != 0 {
		t.Fatalf("groq text must never replace live duplex session, got %d calls", groqMock.Calls())
	}
}

func TestP04_05_GroqMalformedChoicesAndErrorJSONDoNotCrashOrInventReply(t *testing.T) {
	// Direct parser check on missing choices.
	_, err := models.ParseGroqChatResponse([]byte(`{"id":"chatcmpl-123","object":"chat.completion"}`), 200, "")
	if err == nil {
		t.Fatal("expected error when choices missing")
	}
	// Hidden reasoning block is stripped cleanly.
	parsed, err := models.ParseGroqChatResponse([]byte(`{"choices":[{"message":{"content":"<think>secret scratch</think>Final visible Hinglish reply."},"finish_reason":"stop"}]}`), 200, "")
	if err != nil || parsed.VisibleText != "Final visible Hinglish reply." {
		t.Fatalf("expected stripped visible reply, got %+v (err=%v)", parsed, err)
	}

	// End-to-end router check when primary 429s and Groq returns missing choices.
	ctx := context.Background()
	cfg := loadTestConfig(t)
	clk := clock.NewFakeClock(1_000)

	groqSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-groq-secret" {
			t.Fatalf("expected Bearer auth header")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"no-choices"}`))
	}))
	defer groqSrv.Close()

	// Point mock groq handler through real parser on raw JSON without choices.
	chat429 := &models.MockGeminiAdapter{
		Config: cfg.Roles["chat"],
		Name:   policy.RoleChat,
		Handler: func(req models.ProviderRequest) (models.ProviderResponse, error) {
			return models.ProviderResponse{}, &models.ProviderError{Code: "429", StatusCode: 429}
		},
	}
	groqMalformed := &models.MockGroqAdapter{
		Config: cfg.Roles["fallback"],
		Handler: func(req models.ProviderRequest) (models.ProviderResponse, error) {
			return models.ParseGroqChatResponse([]byte(`{"id":"empty","choices":[]}`), 200, "")
		},
	}
	router, _ := models.NewRouter(cfg, map[policy.RoleName]models.ProviderAdapter{
		policy.RoleChat:     chat429,
		policy.RolePlan:     &models.MockGeminiAdapter{Config: cfg.Roles["plan"], Name: policy.RolePlan},
		policy.RoleLive:     &models.MockGeminiAdapter{Config: cfg.Roles["live"], Name: policy.RoleLive},
		policy.RoleFallback: groqMalformed,
	}, clk)

	res := router.Route(ctx, policy.RawModelRequest{
		RequestID:     "p04-05-malformed",
		Owner:         "ajay",
		Purpose:       policy.PurposeSimpleQA,
		Modality:      policy.ModalityText,
		Sensitivity:   policy.DataPublicTest,
		ProviderGrant: true,
		Prompt:        "Reply check",
	})
	if res.ErrorCode != "malformed_response" || res.FinishReason != "FALLBACK_FAILED" {
		t.Fatalf("expected malformed_response without invented answer, got %+v", res)
	}
	if strings.Contains(res.VisibleText, "secret") {
		t.Fatal("leaked hidden content")
	}
}

func TestCircuitBreakerPartialOutputAuth403AndPolicyRefusal(t *testing.T) {
	ctx := context.Background()
	cfg := loadTestConfig(t)
	clk := clock.NewFakeClock(10_000)

	// 1. Partial output keeps incomplete text and does NOT trigger Groq fallback.
	groqMock := &models.MockGroqAdapter{Config: cfg.Roles["fallback"]}
	chatPartial := &models.MockGeminiAdapter{
		Config: cfg.Roles["chat"],
		Name:   policy.RoleChat,
		Handler: func(req models.ProviderRequest) (models.ProviderResponse, error) {
			return models.ProviderResponse{}, &models.ProviderError{
				Code:        "timeout_partial",
				PartialText: "Ajay, mobile check start hua",
			}
		},
	}
	rPartial, _ := models.NewRouter(cfg, map[policy.RoleName]models.ProviderAdapter{
		policy.RoleChat:     chatPartial,
		policy.RolePlan:     &models.MockGeminiAdapter{Config: cfg.Roles["plan"], Name: policy.RolePlan},
		policy.RoleLive:     &models.MockGeminiAdapter{Config: cfg.Roles["live"], Name: policy.RoleLive},
		policy.RoleFallback: groqMock,
	}, clk)
	resPart := rPartial.Route(ctx, policy.RawModelRequest{
		RequestID: "part-1", Owner: "ajay", Purpose: policy.PurposeSimpleQA, Modality: policy.ModalityText,
		Sensitivity: policy.DataPublicTest, ProviderGrant: true, Prompt: "Check status",
	})
	if !resPart.Incomplete || groqMock.Calls() != 0 {
		t.Fatalf("expected incomplete result without Groq fallback, got %+v (groq=%d)", resPart, groqMock.Calls())
	}

	// 2. 403 disables role without fallback; 3 failures in 60s open circuit.
	chat403 := &models.MockGeminiAdapter{
		Config: cfg.Roles["chat"],
		Name:   policy.RoleChat,
		Handler: func(req models.ProviderRequest) (models.ProviderResponse, error) {
			return models.ProviderResponse{}, &models.ProviderError{Code: "403", StatusCode: 403}
		},
	}
	r403, _ := models.NewRouter(cfg, map[policy.RoleName]models.ProviderAdapter{
		policy.RoleChat:     chat403,
		policy.RolePlan:     &models.MockGeminiAdapter{Config: cfg.Roles["plan"], Name: policy.RolePlan},
		policy.RoleLive:     &models.MockGeminiAdapter{Config: cfg.Roles["live"], Name: policy.RoleLive},
		policy.RoleFallback: groqMock,
	}, clk)
	res403 := r403.Route(ctx, policy.RawModelRequest{
		RequestID: "err-403", Owner: "ajay", Purpose: policy.PurposeSimpleQA, Modality: policy.ModalityText,
		Sensitivity: policy.DataPublicTest, ProviderGrant: true, Prompt: "Hello",
	})
	if !res403.SetupRequired || groqMock.Calls() != 0 {
		t.Fatalf("expected SetupRequired with zero fallback on 403, got %+v", res403)
	}

	// 3. Circuit opens after 3 failures within 60s on plan role and recovers after cooldown probe.
	failPlan := true
	planFlaky := &models.MockGeminiAdapter{
		Config: cfg.Roles["plan"],
		Name:   policy.RolePlan,
		Handler: func(req models.ProviderRequest) (models.ProviderResponse, error) {
			if failPlan {
				return models.ProviderResponse{}, &models.ProviderError{Code: "503", StatusCode: 503}
			}
			return models.ProviderResponse{VisibleText: "Plan recovered", FinishReason: "STOP"}, nil
		},
	}
	rCirc, _ := models.NewRouter(cfg, map[policy.RoleName]models.ProviderAdapter{
		policy.RoleChat:     &models.MockGeminiAdapter{Config: cfg.Roles["chat"], Name: policy.RoleChat},
		policy.RolePlan:     planFlaky,
		policy.RoleLive:     &models.MockGeminiAdapter{Config: cfg.Roles["live"], Name: policy.RoleLive},
		policy.RoleFallback: &models.MockGroqAdapter{Config: cfg.Roles["fallback"]},
	}, clk)
	for i := 0; i < 3; i++ {
		_ = rCirc.Route(ctx, policy.RawModelRequest{
			RequestID:     "circ-" + string(rune('a'+i)),
			Owner:         "ajay",
			Purpose:       policy.PurposeComplexPlan,
			Modality:      policy.ModalityMultimodal, // no text fallback so failure stays isolated to circuit test
			Sensitivity:   policy.DataPublicTest,
			ProviderGrant: true,
			Prompt:        "Plan step",
		})
	}
	statuses := rCirc.RoleStatuses()
	if !statuses[1].CircuitOpen {
		t.Fatalf("expected plan circuit open after 3 failures in 60s: %+v", statuses[1])
	}

	// Advance past 60s cooldown -> probe closes circuit cleanly.
	failPlan = false
	clk.AdvanceMS(61_000)
	recRes := rCirc.Route(ctx, policy.RawModelRequest{
		RequestID: "circ-probe", Owner: "ajay", Purpose: policy.PurposeComplexPlan, Modality: policy.ModalityMultimodal,
		Sensitivity: policy.DataPublicTest, ProviderGrant: true, Prompt: "Plan probe",
	})
	if recRes.VisibleText != "Plan recovered" || rCirc.RoleStatuses()[1].CircuitOpen {
		t.Fatalf("expected probe to recover and close circuit, got %+v", recRes)
	}
}
