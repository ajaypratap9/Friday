// Package policy enforces provider configuration invariants, data-class boundaries,
// secret redaction, and safe context normalization before model routing.
package policy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// DataClass represents sensitivity levels from reference/routing.md.
type DataClass string

const (
	DataPublicTest DataClass = "PUBLIC_TEST"
	DataShared     DataClass = "SHARED"
	DataLocalOnly  DataClass = "LOCAL_ONLY"
)

// RoleName identifies one of the four fixed AI credential roles.
type RoleName string

const (
	RoleChat     RoleName = "chat"
	RolePlan     RoleName = "plan"
	RoleLive     RoleName = "live"
	RoleFallback RoleName = "fallback"
)

// Modality represents the input/output mode of an inference request.
type Modality string

const (
	ModalityText       Modality = "text"
	ModalityMultimodal Modality = "multimodal"
	ModalityLiveMedia  Modality = "live_media"
)

// Purpose classifies the user goal to select chat vs plan vs live deterministically.
type Purpose string

const (
	PurposeSimpleQA       Purpose = "simple_qa"
	PurposeSummary        Purpose = "short_summary"
	PurposeClassification Purpose = "classification"
	PurposeComplexPlan    Purpose = "complex_plan"
	PurposeCodeReview     Purpose = "code_review"
	PurposeMultimodal     Purpose = "multimodal_reasoning"
	PurposeLiveSession    Purpose = "live_session"
)

var (
	ErrInvalidConfig    = errors.New("invalid provider configuration")
	ErrLocalOnlyBlocked = errors.New("input is LOCAL_ONLY; outbound cloud inference blocked")
	ErrGrantRequired    = errors.New("explicit provider grant required for outbound inference")
	ErrSecretDetected   = errors.New("potential secret or raw credential detected in input; blocked")
	ErrInvalidRequest   = errors.New("invalid normalized model request")
)

// RoleConfig describes one logical credential slot without storing raw keys.
type RoleConfig struct {
	Provider            string `json:"provider"`
	Account             string `json:"account"`
	Project             string `json:"project"`
	Credential          string `json:"credential"`
	Model               string `json:"model"`
	AlternativeSameRole string `json:"alternative_same_role,omitempty"`
}

// ProvidersConfig mirrors config/providers.example.json and enforces Phase 4 policy invariants.
type ProvidersConfig struct {
	Mode                      string                `json:"mode"`
	AllowPaid                 bool                  `json:"allow_paid"`
	Roles                     map[string]RoleConfig `json:"roles"`
	FallbackOn                []string              `json:"fallback_on"`
	FallbackFrom              []string              `json:"fallback_from"`
	FallbackModalities        []string              `json:"fallback_modalities"`
	MaxFallbacks              int                   `json:"max_fallbacks"`
	AllowCrossAccountRotation bool                  `json:"allow_cross_account_rotation"`
	AllowUnattendedMedia      bool                  `json:"allow_unattended_media"`
}

// SecretResolver fetches an API key for a credential alias strictly on the server.
type SecretResolver interface {
	Resolve(alias string) (string, bool)
}

// EnvSecretResolver reads credential aliases from process environment variables.
type EnvSecretResolver struct{}

// Resolve returns the non-empty secret value for alias without logging or exposing it.
func (EnvSecretResolver) Resolve(alias string) (string, bool) {
	if strings.TrimSpace(alias) == "" {
		return "", false
	}
	v := strings.TrimSpace(os.Getenv(alias))
	return v, v != ""
}

// RoleAvailability reports non-secret readiness of each configured role independently.
type RoleAvailability struct {
	Role      RoleName `json:"role"`
	Provider  string   `json:"provider"`
	Account   string   `json:"account"`
	Project   string   `json:"project"`
	Model     string   `json:"model"`
	Available bool     `json:"available"`
	Reason    string   `json:"reason"`
}

// ContextItem is a classified piece of context attached to a prompt.
type ContextItem struct {
	Kind       string    `json:"kind"` // e.g., "fact", "snippet", "webpage_untrusted", "raw_cookie", "mic_buffer"
	DataClass  DataClass `json:"data_class"`
	Untrusted  bool      `json:"untrusted"`
	Text       string    `json:"text"`
	SourceRef  string    `json:"source_ref,omitempty"`
}

// InlineAttachment holds an uploaded binary/text excerpt attached to a model inference turn.
type InlineAttachment struct {
	Name        string `json:"name"`
	MimeType    string `json:"mime_type"`
	Base64Data  string `json:"base64_data,omitempty"`
	TextExcerpt string `json:"text_excerpt,omitempty"`
}

// RawModelRequest is the unvalidated input received from internal coordinator components.
type RawModelRequest struct {
	RequestID         string             `json:"request_id"`
	Owner             string             `json:"owner"`
	Purpose           Purpose            `json:"purpose"`
	Modality          Modality           `json:"modality"`
	Sensitivity       DataClass          `json:"sensitivity"`
	ProviderGrant     bool               `json:"provider_grant"`
	LiveSessionActive bool               `json:"live_session_active"`
	LiveMediaEnabled  bool               `json:"live_media_enabled"` // disabled until Phase 10
	PreferredRole     RoleName           `json:"preferred_role,omitempty"`
	DeadlineMS        int64              `json:"deadline_ms,omitempty"`
	ReadOnly          bool               `json:"-"` // derived strictly server-side from role
	Prompt            string             `json:"prompt"`
	ContextItems      []ContextItem      `json:"context_items,omitempty"`
	Attachments       []InlineAttachment `json:"attachments,omitempty"`
}

// NormalizedRequest is a redacted, bounded, policy-checked request ready for model routing.
type NormalizedRequest struct {
	RequestID         string             `json:"request_id"`
	Owner             string             `json:"owner"`
	Role              RoleName           `json:"role"`
	Purpose           Purpose            `json:"purpose"`
	Modality          Modality           `json:"modality"`
	EffectiveClass    DataClass          `json:"effective_class"`
	ProviderGrant     bool               `json:"provider_grant"`
	LiveSessionActive bool               `json:"live_session_active"`
	DeadlineMS        int64              `json:"deadline_ms"`
	ReadOnly          bool               `json:"-"`
	Prompt            string             `json:"prompt"`
	RedactedContext   []ContextItem      `json:"redacted_context"`
	Attachments       []InlineAttachment `json:"attachments,omitempty"`
	DroppedItems      int                `json:"dropped_items"`
}

// ProposedAction represents an unexecuted model suggestion requiring independent policy verification.
type ProposedAction struct {
	Operation   string `json:"operation"`
	Target      string `json:"target"`
	GrantChange bool   `json:"grant_change,omitempty"`
	Deploy      bool   `json:"deploy,omitempty"`
	HostInstall bool   `json:"host_install,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// LoadAndValidateConfig parses and enforces all Phase 4 routing and credential invariants.
func LoadAndValidateConfig(raw []byte) (ProvidersConfig, error) {
	var cfg ProvidersConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("%w: parse json: %v", ErrInvalidConfig, err)
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// Validate checks fixed role separation, distinct Google accounts/projects, and anti-rotation rules.
func (c ProvidersConfig) Validate() error {
	if c.Mode != "mock" && c.Mode != "live" {
		return fmt.Errorf("%w: mode must be mock or live", ErrInvalidConfig)
	}
	if c.AllowCrossAccountRotation {
		return fmt.Errorf("%w: allow_cross_account_rotation must be false", ErrInvalidConfig)
	}
	if c.AllowPaid {
		return fmt.Errorf("%w: allow_paid must remain false in baseline policy", ErrInvalidConfig)
	}
	if c.AllowUnattendedMedia {
		return fmt.Errorf("%w: allow_unattended_media must be false", ErrInvalidConfig)
	}
	if c.MaxFallbacks < 0 || c.MaxFallbacks > 1 {
		return fmt.Errorf("%w: max_fallbacks must be 0 or 1", ErrInvalidConfig)
	}
	if len(c.Roles) != 4 {
		return fmt.Errorf("%w: exactly 4 roles required (chat, plan, live, fallback)", ErrInvalidConfig)
	}

	requiredRoles := []RoleName{RoleChat, RolePlan, RoleLive, RoleFallback}
	accounts := make(map[string]bool)
	googleProjects := make(map[string]bool)
	credentials := make(map[string]bool)

	for _, r := range requiredRoles {
		rc, ok := c.Roles[string(r)]
		if !ok {
			return fmt.Errorf("%w: missing role %q", ErrInvalidConfig, r)
		}
		if rc.Provider == "" || rc.Account == "" || rc.Project == "" || rc.Credential == "" || rc.Model == "" {
			return fmt.Errorf("%w: role %q has empty required field", ErrInvalidConfig, r)
		}
		if accounts[rc.Account] {
			return fmt.Errorf("%w: duplicate account %q across roles", ErrInvalidConfig, rc.Account)
		}
		accounts[rc.Account] = true
		if credentials[rc.Credential] {
			return fmt.Errorf("%w: duplicate credential alias %q", ErrInvalidConfig, rc.Credential)
		}
		credentials[rc.Credential] = true

		if r == RoleFallback {
			if rc.Provider != "groq" {
				return fmt.Errorf("%w: fallback provider must be groq", ErrInvalidConfig)
			}
		} else {
			if rc.Provider != "gemini" {
				return fmt.Errorf("%w: role %q provider must be gemini", ErrInvalidConfig, r)
			}
			if googleProjects[rc.Project] {
				return fmt.Errorf("%w: duplicate Google project %q", ErrInvalidConfig, rc.Project)
			}
			googleProjects[rc.Project] = true
		}
	}

	for _, from := range c.FallbackFrom {
		if from != string(RoleChat) && from != string(RolePlan) {
			return fmt.Errorf("%w: fallback_from cannot include %q", ErrInvalidConfig, from)
		}
	}
	for _, mod := range c.FallbackModalities {
		if mod != string(ModalityText) {
			return fmt.Errorf("%w: fallback_modalities may only include text, got %q", ErrInvalidConfig, mod)
		}
	}
	return nil
}

// InspectRoleReadiness evaluates availability of all 4 roles independently without failing startup in mock mode.
func InspectRoleReadiness(cfg ProvidersConfig, resolver SecretResolver) []RoleAvailability {
	order := []RoleName{RoleChat, RolePlan, RoleLive, RoleFallback}
	out := make([]RoleAvailability, 0, 4)
	for _, r := range order {
		rc := cfg.Roles[string(r)]
		item := RoleAvailability{
			Role:     r,
			Provider: rc.Provider,
			Account:  rc.Account,
			Project:  rc.Project,
			Model:    rc.Model,
		}
		if cfg.Mode == "mock" {
			item.Available = true
			item.Reason = "mock_adapter_active"
		} else if resolver == nil {
			item.Available = false
			item.Reason = "setup_required:no_secret_resolver"
		} else if _, ok := resolver.Resolve(rc.Credential); !ok {
			item.Available = false
			item.Reason = fmt.Sprintf("setup_required:missing_%s", rc.Credential)
		} else {
			item.Available = true
			item.Reason = "credential_configured"
		}
		out = append(out, item)
	}
	return out
}

// CombineDataClass returns the most restrictive sensitivity across primary and context items.
func CombineDataClass(base DataClass, items []ContextItem) DataClass {
	eff := normalizeDataClass(base)
	for _, it := range items {
		c := normalizeDataClass(it.DataClass)
		if c == DataLocalOnly {
			return DataLocalOnly
		}
		if c == DataShared && eff == DataPublicTest {
			eff = DataShared
		}
	}
	return eff
}

func normalizeDataClass(c DataClass) DataClass {
	switch c {
	case DataPublicTest, DataShared, DataLocalOnly:
		return c
	default:
		return DataLocalOnly
	}
}

// ContainsPotentialSecret checks text for raw keys, PEM blocks, or bearer secrets.
func ContainsPotentialSecret(text string) bool {
	if text == "" {
		return false
	}
	lower := strings.ToLower(text)
	for _, marker := range []string{
		"aiza",   // Google API keys
		"aq.ab8", // Google AI Studio project tokens
		"gsk_",   // Groq API keys
		"sk-ant-",
		"sk-proj-",
		"-----begin ",
		"authorization: bearer ",
		"x-api-key:",
		"cookie:",
		"set-cookie:",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// NormalizeRequest enforces classification boundaries, drops sensitive artifacts, detects secrets,
// and selects the single deterministic target role.
func NormalizeRequest(raw RawModelRequest) (NormalizedRequest, error) {
	var zero NormalizedRequest
	if strings.TrimSpace(raw.RequestID) == "" || strings.TrimSpace(raw.Prompt) == "" {
		return zero, fmt.Errorf("%w: request_id and prompt are required", ErrInvalidRequest)
	}
	if ContainsPotentialSecret(raw.Prompt) {
		return zero, ErrSecretDetected
	}

	effClass := CombineDataClass(raw.Sensitivity, raw.ContextItems)
	if effClass == DataLocalOnly {
		return zero, ErrLocalOnlyBlocked
	}
	if !raw.ProviderGrant {
		return zero, ErrGrantRequired
	}

	var kept []ContextItem
	dropped := 0
	for _, item := range raw.ContextItems {
		if ContainsPotentialSecret(item.Text) {
			return zero, ErrSecretDetected
		}
		switch item.Kind {
		case "raw_cookie", "device_key", "mic_buffer", "browser_profile", "otp":
			dropped++
			continue
		}
		kept = append(kept, item)
	}

	role := selectRole(raw)
	if raw.ReadOnly {
		role = RoleChat
	}
	if role == RoleLive {
		if !raw.LiveSessionActive {
			return zero, fmt.Errorf("%w: live role requires an active consented user session", ErrGrantRequired)
		}
		if !raw.LiveMediaEnabled {
			return zero, fmt.Errorf("%w: live media requires explicit call toggle activation", ErrInvalidRequest)
		}
	}

	deadline := raw.DeadlineMS
	if deadline <= 0 {
		if role == RolePlan {
			deadline = 60_000
		} else {
			deadline = 12_000
		}
	}

	return NormalizedRequest{
		RequestID:         strings.TrimSpace(raw.RequestID),
		Owner:             strings.TrimSpace(raw.Owner),
		Role:              role,
		Purpose:           raw.Purpose,
		Modality:          raw.Modality,
		EffectiveClass:    effClass,
		ProviderGrant:     raw.ProviderGrant,
		LiveSessionActive: raw.LiveSessionActive,
		DeadlineMS:        deadline,
		ReadOnly:          raw.ReadOnly,
		Prompt:            strings.TrimSpace(raw.Prompt),
		RedactedContext:   kept,
		Attachments:       sanitizeAttachments(raw.Attachments),
		DroppedItems:      dropped,
	}, nil
}

func sanitizeAttachments(in []InlineAttachment) []InlineAttachment {
	if len(in) == 0 {
		return nil
	}
	out := make([]InlineAttachment, 0, len(in))
	for _, a := range in {
		if ContainsPotentialSecret(a.TextExcerpt) || ContainsPotentialSecret(a.Name) {
			continue
		}
		if len(a.Base64Data) > 4*1024*1024 {
			continue
		}
		out = append(out, a)
		if len(out) >= 4 {
			break
		}
	}
	return out
}

func selectRole(raw RawModelRequest) RoleName {
	if raw.Modality == ModalityLiveMedia || raw.Purpose == PurposeLiveSession || raw.PreferredRole == RoleLive {
		return RoleLive
	}
	if raw.Modality == ModalityMultimodal ||
		raw.Purpose == PurposeComplexPlan ||
		raw.Purpose == PurposeCodeReview ||
		raw.Purpose == PurposeMultimodal ||
		raw.PreferredRole == RolePlan {
		return RolePlan
	}
	return RoleChat
}

// ValidateProposedActions filters/rejects model suggestions that try to escalate privileges,
// deploy to production, install on the host, or originate from untrusted webpage instructions.
func ValidateProposedActions(req NormalizedRequest, proposals []ProposedAction) (accepted []ProposedAction, rejected []string) {
	hasUntrustedInput := false
	for _, ctx := range req.RedactedContext {
		if ctx.Untrusted || ctx.Kind == "webpage_untrusted" {
			hasUntrustedInput = true
			break
		}
	}

	for _, p := range proposals {
		if req.ReadOnly {
			rejected = append(rejected, fmt.Sprintf("%s:%s(teammate_read_only)", p.Operation, p.Target))
			continue
		}
		if p.GrantChange || p.Deploy || p.HostInstall {
			rejected = append(rejected, fmt.Sprintf("%s:%s(requires_explicit_owner_decision)", p.Operation, p.Target))
			continue
		}
		if hasUntrustedInput && isWriteOrPrivilegedOp(p.Operation) {
			rejected = append(rejected, fmt.Sprintf("%s:%s(untrusted_context_cannot_expand_intent)", p.Operation, p.Target))
			continue
		}
		if p.Operation == "" {
			rejected = append(rejected, "empty_operation")
			continue
		}
		accepted = append(accepted, p)
	}
	return accepted, rejected
}

func isWriteOrPrivilegedOp(op string) bool {
	lower := strings.ToLower(op)
	for _, prefix := range []string{"shell.", "fs.upload", "fs.delete", "deploy.", "grant.", "pkg.install", "browser.submit", "mail.send"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}
