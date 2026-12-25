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

const defaultGroqEndpoint = "https://api.groq.com/openai/v1/chat/completions"

// GroqAdapter calls Groq's OpenAI-compatible plain-text chat completions endpoint with tools disabled.
type GroqAdapter struct {
	role     policy.RoleConfig
	apiKey   string
	endpoint string
	client   *http.Client
}

// NewGroqAdapter builds the Groq rescue adapter using server-resolved apiKey.
func NewGroqAdapter(cfg policy.RoleConfig, apiKey string, client *http.Client) *GroqAdapter {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return &GroqAdapter{
		role:     cfg,
		apiKey:   apiKey,
		endpoint: defaultGroqEndpoint,
		client:   client,
	}
}

func (g *GroqAdapter) Role() policy.RoleName { return policy.RoleFallback }
func (g *GroqAdapter) Account() string       { return g.role.Account }
func (g *GroqAdapter) Project() string       { return g.role.Project }
func (g *GroqAdapter) ModelID() string       { return g.role.Model }

// Infer executes a bounded plain-text fallback call with browser/tools/execution disabled.
func (g *GroqAdapter) Infer(ctx context.Context, req ProviderRequest) (ProviderResponse, error) {
	if strings.TrimSpace(g.apiKey) == "" {
		return ProviderResponse{}, &ProviderError{
			Code:    "setup_required",
			Message: "missing credential for groq fallback",
		}
	}
	if req.Modality != policy.ModalityText {
		return ProviderResponse{}, &ProviderError{
			Code:    "unsupported_modality",
			Message: "groq fallback permits text modality only",
		}
	}

	messages := []map[string]string{
		{"role": "system", "content": DefaultSystemPrompt(req.ReadOnly)},
	}
	var userMsg strings.Builder
	for _, item := range req.RedactedContext {
		switch item.Kind {
		case "history_user":
			if txt := strings.TrimSpace(item.Text); txt != "" {
				messages = append(messages, map[string]string{"role": "user", "content": txt})
			}
		case "history_model":
			if txt := strings.TrimSpace(item.Text); txt != "" {
				messages = append(messages, map[string]string{"role": "assistant", "content": txt})
			}
		default:
			userMsg.WriteString("[")
			userMsg.WriteString(item.Kind)
			userMsg.WriteString("] ")
			userMsg.WriteString(item.Text)
			userMsg.WriteByte('\n')
		}
	}
	userMsg.WriteString(req.Prompt)
	messages = append(messages, map[string]string{"role": "user", "content": userMsg.String()})

	payload, err := json.Marshal(map[string]any{
		"model":       g.role.Model,
		"temperature": 0.2,
		"max_tokens":  512,
		"tool_choice": "none",
		"messages":    messages,
	})
	if err != nil {
		return ProviderResponse{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, g.endpoint, bytes.NewReader(payload))
	if err != nil {
		return ProviderResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+g.apiKey)
	httpReq.Header.Set("User-Agent", "FRIDAY-Coordinator/1.0")

	start := time.Now()
	resp, err := g.client.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return ProviderResponse{}, &ProviderError{Code: "timeout_before_output", Message: "groq fallback timed out"}
		}
		return ProviderResponse{}, &ProviderError{Code: "503", StatusCode: 503, Message: "groq transport error"}
	}
	defer func() { _ = resp.Body.Close() }()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return ProviderResponse{}, &ProviderError{Code: "502", StatusCode: 502, Message: "read groq response failed"}
	}

	parsed, parseErr := ParseGroqChatResponse(rawBody, resp.StatusCode, resp.Header.Get("Retry-After"))
	if parseErr != nil {
		return ProviderResponse{}, parseErr
	}
	parsed.RequestID = req.RequestID
	parsed.AttemptID = req.AttemptID
	parsed.Role = policy.RoleFallback
	parsed.Account = g.role.Account
	parsed.Project = g.role.Project
	parsed.Model = g.role.Model
	parsed.LatencyMS = time.Since(start).Milliseconds()
	return parsed, nil
}

// ParseGroqChatResponse parses provider error JSON before checking choices, rejects missing/empty
// choices without crashing, and strips any hidden reasoning blocks.
func ParseGroqChatResponse(raw []byte, statusCode int, retryAfterHeader string) (ProviderResponse, error) {
	var envelope struct {
		Error *struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    string `json:"code"`
		} `json:"error"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}

	if err := json.Unmarshal(raw, &envelope); err != nil {
		return ProviderResponse{}, &ProviderError{
			Code:       "malformed_response",
			StatusCode: statusCode,
			Message:    "invalid JSON from groq",
		}
	}

	if envelope.Error != nil || statusCode >= 400 {
		code := strconv.Itoa(statusCode)
		if statusCode == 0 && envelope.Error != nil && envelope.Error.Code != "" {
			code = envelope.Error.Code
		}
		return ProviderResponse{}, &ProviderError{
			Code:         code,
			StatusCode:   statusCode,
			RetryAfterMS: parseRetryAfterMS(retryAfterHeader),
			Message:      "groq error response",
		}
	}

	if len(envelope.Choices) == 0 {
		return ProviderResponse{}, &ProviderError{
			Code:    "malformed_response",
			Message: "groq response missing choices",
		}
	}

	visible := stripHiddenReasoning(envelope.Choices[0].Message.Content)
	if strings.TrimSpace(visible) == "" {
		return ProviderResponse{}, &ProviderError{
			Code:    "malformed_response",
			Message: "groq returned empty message content",
		}
	}

	return ProviderResponse{
		VisibleText:  visible,
		FinishReason: envelope.Choices[0].FinishReason,
		Usage: TokenUsage{
			InputTokens:  envelope.Usage.PromptTokens,
			OutputTokens: envelope.Usage.CompletionTokens,
		},
	}, nil
}

func stripHiddenReasoning(content string) string {
	for {
		start := strings.Index(content, "<think>")
		if start == -1 {
			break
		}
		end := strings.Index(content[start:], "</think>")
		if end == -1 {
			content = content[:start]
			break
		}
		content = content[:start] + content[start+end+len("</think>"):]
	}
	return strings.TrimSpace(content)
}

// MockGroqAdapter provides deterministic fallback inference and raw JSON error simulation.
type MockGroqAdapter struct {
	Config  policy.RoleConfig
	Handler func(req ProviderRequest) (ProviderResponse, error)
	calls   atomic.Int64
}

func (m *MockGroqAdapter) Role() policy.RoleName { return policy.RoleFallback }
func (m *MockGroqAdapter) Account() string       { return m.Config.Account }
func (m *MockGroqAdapter) Project() string       { return m.Config.Project }
func (m *MockGroqAdapter) ModelID() string       { return m.Config.Model }
func (m *MockGroqAdapter) Calls() int64          { return m.calls.Load() }

func (m *MockGroqAdapter) Infer(_ context.Context, req ProviderRequest) (ProviderResponse, error) {
	m.calls.Add(1)
	if m.Handler != nil {
		resp, err := m.Handler(req)
		if err != nil {
			return resp, err
		}
		resp.RequestID = req.RequestID
		resp.AttemptID = req.AttemptID
		resp.Role = policy.RoleFallback
		resp.Account = m.Config.Account
		resp.Project = m.Config.Project
		resp.Model = m.Config.Model
		resp.Simulated = true
		return resp, nil
	}
	return ProviderResponse{
		RequestID:    req.RequestID,
		AttemptID:    req.AttemptID,
		Role:         policy.RoleFallback,
		Account:      m.Config.Account,
		Project:      m.Config.Project,
		Model:        m.Config.Model,
		VisibleText:  fmt.Sprintf("[SIMULATED FALLBACK %s/%s] %s", m.Config.Account, m.Config.Model, req.Prompt),
		FinishReason: "stop",
		Usage:        TokenUsage{InputTokens: 14, OutputTokens: 10},
		Simulated:    true,
		LatencyMS:    22,
	}, nil
}
