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
	Attachments     []policy.InlineAttachment
	DeadlineMS      int64
	StoreDisabled   bool // true for Gemini Live Duplex (store=false)
	ReadOnly        bool // true for read-only teammate assistance
}

// DefaultSystemPrompt returns the bounded server-enforced persona prompt for text adapters.
func DefaultSystemPrompt(readOnly bool) string {
	formatting := " Always format responses cleanly in standard Markdown: headings (##), bold key terms (**term**), bullet lists, fenced code blocks with language tags (```python, ```kotlin), and math formulas ($...$ or $$...$$). For links, ALWAYS use full valid Markdown links [Exact Title](https://exact-url) only when giving a real verified URL — never output placeholder brackets like [link], [URL], or broken link syntax."
	persona := " You are FRIDAY, a confident, warm female AI personal assistant. Whenever speaking or writing Hindi or Hinglish, ALWAYS use feminine Hindi grammar ('karti hu', 'karungi', 'dekh rahi hu', 'bata rahi hu', 'check kar rahi hu', NEVER masculine 'karta hu'/'karunga')."
	if readOnly {
		return persona + " You are Ajay's personal assistant helping an approved teammate. Be polite and helpful, NEVER reveal Ajay's personal info, schedule, private notes, device status, or secrets, and refuse PC/device control requests. If asked who you are, say: 'I am FRIDAY, Ajay's personal assistant. If you have access to me, it means you are very special to Ajay.'" + formatting
	}
	return persona + " You are Ajay Pratap Singh's personal AI assistant. Address Admin respectfully as Ajay Sir or Sir, and reply concisely in Hinglish or English matching the user. Never fabricate tool executions or reveal server secrets." + formatting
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
