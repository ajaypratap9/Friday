// Package models implements fixed-role Gemini and Groq provider adapters,
// circuit breaking, attempt fencing, and policy-bounded routing.
package models

import (
	"context"
	"fmt"

	"github.com/ajay/friday/internal/policy"
)

// ProviderRequest is the minimal redacted payload handed to a single provider adapter.
type ProviderRequest struct {
	RequestID       string
	AttemptID       string
	Role            policy.RoleName
	Model           string
	Modality        policy.Modality
	Prompt          string
	RedactedContext []policy.ContextItem
	DeadlineMS      int64
	StoreDisabled   bool // true for Gemini Live Duplex (store=false)
}

// TokenUsage tracks provider token consumption for telemetry without storing prompts.
type TokenUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// ProviderResponse is the normalized adapter output prior to policy action checks.
type ProviderResponse struct {
	RequestID       string                  `json:"request_id"`
	AttemptID       string                  `json:"attempt_id"`
	Role            policy.RoleName         `json:"role"`
	Account         string                  `json:"account"`
	Project         string                  `json:"project"`
	Model           string                  `json:"model"`
	VisibleText     string                  `json:"visible_text"`
	ProposedActions []policy.ProposedAction `json:"proposed_actions,omitempty"`
	Usage           TokenUsage              `json:"usage"`
	FinishReason    string                  `json:"finish_reason"`
	ErrorCode       string                  `json:"error_code,omitempty"`
	Simulated       bool                    `json:"simulated"`
	LatencyMS       int64                   `json:"latency_ms"`
}

// ProviderError carries structured failure codes, retry hints, and optional partial text.
type ProviderError struct {
	Code         string
	StatusCode   int
	RetryAfterMS int64
	PartialText  string
	Message      string
}

func (e *ProviderError) Error() string {
	return fmt.Sprintf("provider error [%s]: %s", e.Code, e.Message)
}

// ProviderAdapter defines the typed interface shared by Gemini and Groq adapters.
type ProviderAdapter interface {
	Role() policy.RoleName
	Account() string
	Project() string
	ModelID() string
	Infer(ctx context.Context, req ProviderRequest) (ProviderResponse, error)
}
