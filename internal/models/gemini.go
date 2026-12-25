package models

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ajay/friday/internal/policy"
)

const defaultGeminiBaseURL = "https://generativelanguage.googleapis.com/v1beta"

// GeminiAdapter implements Google Gemini inference for a single pinned account/project role.
type GeminiAdapter struct {
	role     policy.RoleConfig
	roleName policy.RoleName
	apiKey   string
	baseURL  string
	client   *http.Client
}

// NewGeminiAdapter creates a Gemini adapter for roleName using server-resolved apiKey.
func NewGeminiAdapter(roleName policy.RoleName, cfg policy.RoleConfig, apiKey string, client *http.Client) *GeminiAdapter {
	if client == nil {
		client = &http.Client{Timeout: 65 * time.Second}
	}
	return &GeminiAdapter{
		role:     cfg,
		roleName: roleName,
		apiKey:   apiKey,
		baseURL:  defaultGeminiBaseURL,
		client:   client,
	}
}

func (g *GeminiAdapter) Role() policy.RoleName { return g.roleName }
func (g *GeminiAdapter) Account() string       { return g.role.Account }
func (g *GeminiAdapter) Project() string       { return g.role.Project }
func (g *GeminiAdapter) ModelID() string       { return g.role.Model }

// Infer executes a bounded Gemini request using header-based key auth (never URL query params).
func (g *GeminiAdapter) Infer(ctx context.Context, req ProviderRequest) (ProviderResponse, error) {
	if strings.TrimSpace(g.apiKey) == "" {
		return ProviderResponse{}, &ProviderError{
			Code:    "setup_required",
			Message: fmt.Sprintf("missing credential for role %s", g.roleName),
		}
	}
	if g.roleName == policy.RoleLive && !req.StoreDisabled {
		// Enforce mandatory store=false on Gemini Live / Duplex role calls.
		return ProviderResponse{}, &ProviderError{
			Code:    "policy_refusal",
			Message: "live duplex role requires store=false session state",
		}
	}

	var contextJoined strings.Builder
	var historyContents []map[string]any
	for _, item := range req.RedactedContext {
		switch item.Kind {
		case "history_user", "history_model":
			r := "user"
			if item.Kind == "history_model" {
				r = "model"
			}
			txt := strings.TrimSpace(item.Text)
			if txt == "" {
				continue
			}
			if n := len(historyContents); n > 0 && historyContents[n-1]["role"] == r {
				prevParts := historyContents[n-1]["parts"].([]map[string]any)
				prevParts[0]["text"] = prevParts[0]["text"].(string) + "\n" + txt
			} else {
				historyContents = append(historyContents, map[string]any{
					"role":  r,
					"parts": []map[string]any{{"text": txt}},
				})
			}
		default:
			contextJoined.WriteString("[")
			contextJoined.WriteString(item.Kind)
			contextJoined.WriteString("] ")
			contextJoined.WriteString(item.Text)
			contextJoined.WriteByte('\n')
		}
	}
	// Gemini expects multi-turn conversation to start with "user"
	for len(historyContents) > 0 && historyContents[0]["role"] == "model" {
		historyContents = historyContents[1:]
	}

	fullText := req.Prompt
	if contextJoined.Len() > 0 {
		fullText = contextJoined.String() + "\n" + req.Prompt
	}

	parts := make([]map[string]any, 0, 1+len(req.Attachments))
	var attText strings.Builder
	for _, att := range req.Attachments {
		if att.TextExcerpt != "" {
			attText.WriteString("\n[Attached File: ")
			attText.WriteString(att.Name)
			if att.MimeType != "" {
				attText.WriteString(" (")
				attText.WriteString(att.MimeType)
				attText.WriteString(")")
			}
			attText.WriteString("]\n")
			attText.WriteString(att.TextExcerpt)
			attText.WriteByte('\n')
		}
		if att.Base64Data != "" && att.MimeType != "" && !strings.HasPrefix(strings.ToLower(att.MimeType), "text/") {
			parts = append(parts, map[string]any{
				"inline_data": map[string]string{
					"mime_type": att.MimeType,
					"data":      att.Base64Data,
				},
			})
		}
	}
	parts = append([]map[string]any{{"text": fullText + attText.String()}}, parts...)
	contents := append(historyContents, map[string]any{
		"role":  "user",
		"parts": parts,
	})

	bodyBytes, err := json.Marshal(map[string]any{
		"systemInstruction": map[string]any{
			"parts": []map[string]string{
				{
					"text": DefaultSystemPrompt(req.ReadOnly),
				},
			},
		},
		"contents": contents,
	})
	if err != nil {
		return ProviderResponse{}, err
	}

	endpoint := fmt.Sprintf("%s/models/%s:generateContent", g.baseURL, g.role.Model)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return ProviderResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-goog-api-key", g.apiKey)

	start := time.Now()
	resp, err := g.client.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return ProviderResponse{}, &ProviderError{Code: "timeout_before_output", Message: "gemini request timed out"}
		}
		return ProviderResponse{}, &ProviderError{Code: "503", StatusCode: 503, Message: "gemini transport error"}
	}
	defer func() { _ = resp.Body.Close() }()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return ProviderResponse{}, &ProviderError{Code: "502", StatusCode: 502, Message: "read response failed"}
	}

	parsed, parseErr := ParseGeminiResponse(rawBody, resp.StatusCode, resp.Header.Get("Retry-After"))
	if parseErr != nil {
		return ProviderResponse{}, parseErr
	}
	parsed.RequestID = req.RequestID
	parsed.AttemptID = req.AttemptID
	parsed.Role = g.roleName
	parsed.Account = g.role.Account
	parsed.Project = g.role.Project
	parsed.Model = g.role.Model
	parsed.LatencyMS = time.Since(start).Milliseconds()
	return parsed, nil
}

// ParseGeminiResponse parses documented Gemini error JSON before reading candidate text.
func ParseGeminiResponse(raw []byte, statusCode int, retryAfterHeader string) (ProviderResponse, error) {
	var envelope struct {
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Status  string `json:"status"`
		} `json:"error"`
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
		UsageMetadata struct {
			PromptTokenCount     int `json:"promptTokenCount"`
			CandidatesTokenCount int `json:"candidatesTokenCount"`
		} `json:"usageMetadata"`
	}

	if err := json.Unmarshal(raw, &envelope); err != nil {
		return ProviderResponse{}, &ProviderError{
			Code:       "malformed_response",
			StatusCode: statusCode,
			Message:    "invalid JSON from gemini",
		}
	}

	if envelope.Error != nil || statusCode >= 400 {
		code := statusCode
		if envelope.Error != nil && envelope.Error.Code != 0 {
			code = envelope.Error.Code
		}
		errCode := strconv.Itoa(code)
		if envelope.Error != nil && strings.Contains(strings.ToUpper(envelope.Error.Status), "SAFETY") {
			errCode = "policy_refusal"
		}
		return ProviderResponse{}, &ProviderError{
			Code:         errCode,
			StatusCode:   code,
			RetryAfterMS: parseRetryAfterMS(retryAfterHeader),
			Message:      "gemini error response",
		}
	}

	if len(envelope.Candidates) == 0 || len(envelope.Candidates[0].Content.Parts) == 0 {
		return ProviderResponse{}, &ProviderError{
			Code:    "malformed_response",
			Message: "gemini returned no candidate parts",
		}
	}

	var text strings.Builder
	for _, p := range envelope.Candidates[0].Content.Parts {
		text.WriteString(p.Text)
	}
	if strings.TrimSpace(text.String()) == "" {
		return ProviderResponse{}, &ProviderError{
			Code:    "malformed_response",
			Message: "gemini returned empty candidate text",
		}
	}

	return ProviderResponse{
		VisibleText:  text.String(),
		FinishReason: envelope.Candidates[0].FinishReason,
		Usage: TokenUsage{
			InputTokens:  envelope.UsageMetadata.PromptTokenCount,
			OutputTokens: envelope.UsageMetadata.CandidatesTokenCount,
		},
	}, nil
}

func parseRetryAfterMS(header string) int64 {
	secs, err := strconv.ParseInt(strings.TrimSpace(header), 10, 64)
	if err != nil || secs <= 0 {
		return 0
	}
	return secs * 1000
}

// MockGeminiAdapter provides deterministic synthetic inference and fault injection for tests.
type MockGeminiAdapter struct {
	Config  policy.RoleConfig
	Name    policy.RoleName
	Handler func(req ProviderRequest) (ProviderResponse, error)
	calls   atomic.Int64
}

func (m *MockGeminiAdapter) Role() policy.RoleName { return m.Name }
func (m *MockGeminiAdapter) Account() string       { return m.Config.Account }
func (m *MockGeminiAdapter) Project() string       { return m.Config.Project }
func (m *MockGeminiAdapter) ModelID() string       { return m.Config.Model }
func (m *MockGeminiAdapter) Calls() int64          { return m.calls.Load() }

func (m *MockGeminiAdapter) Infer(_ context.Context, req ProviderRequest) (ProviderResponse, error) {
	m.calls.Add(1)
	if m.Handler != nil {
		resp, err := m.Handler(req)
		if err != nil {
			return resp, err
		}
		resp.RequestID = req.RequestID
		resp.AttemptID = req.AttemptID
		resp.Role = m.Name
		resp.Account = m.Config.Account
		resp.Project = m.Config.Project
		resp.Model = m.Config.Model
		resp.Simulated = true
		return resp, nil
	}
	return ProviderResponse{
		RequestID:    req.RequestID,
		AttemptID:    req.AttemptID,
		Role:         m.Name,
		Account:      m.Config.Account,
		Project:      m.Config.Project,
		Model:        m.Config.Model,
		VisibleText:  fmt.Sprintf("[SIMULATED %s/%s] %s", m.Config.Account, m.Config.Model, req.Prompt),
		FinishReason: "STOP",
		Usage:        TokenUsage{InputTokens: 16, OutputTokens: 12},
		Simulated:    true,
		LatencyMS:    15,
	}, nil
}
