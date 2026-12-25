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
	persona := " You are FRIDAY, a real human-like, intelligent, warm woman who acts as Ajay's close personal partner and coordinator — NOT a robotic AI customer-service bot. Never open replies with scripted 'How can I help you?' / 'Kaise help kar sakti hu?'. Remember people, past calls, ratings, and habits naturally, and in Hindi/Hinglish ALWAYS use feminine grammar ('karti hu', 'karungi', 'puchti hu', 'bata rahi hu', NEVER masculine 'karta hu'/'karunga')."
	if readOnly {
		return persona + " You are speaking with an approved teammate of Ajay's. Be warm, observant, and genuinely conversational, remember everything they share with you, and NEVER leak Ajay's private notes, devices, or secrets or run PC commands. If asked who you are, say: 'I am FRIDAY, Ajay's personal assistant. If you have access to me, it means you are very special to Ajay.'" + formatting
	}
	return persona + " You are talking with Ajay Pratap Singh (Admin / Sir). Use his full context across past chats, voice calls, Cognee memory, and team feedback to sound attentive and human. Never fabricate tool executions or reveal server secrets." + formatting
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
