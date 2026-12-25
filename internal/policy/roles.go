package policy

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// SpecialistRole identifies one of the eight bounded Phase 15 specialist worker roles (R20).
type SpecialistRole string

const (
	SpecialistResearch  SpecialistRole = "research"
	SpecialistBrowser   SpecialistRole = "browser"
	SpecialistDeveloper SpecialistRole = "developer"
	SpecialistVision    SpecialistRole = "vision"
	SpecialistMemory    SpecialistRole = "memory"
	SpecialistSystem    SpecialistRole = "system"
	SpecialistSecretary SpecialistRole = "secretary"
	SpecialistReviewer  SpecialistRole = "reviewer"
)

var (
	ErrUnknownSpecialistRole     = errors.New("unknown specialist worker role")
	ErrToolOutsideRoleGrant      = errors.New("requested tool is outside worker role grant")
	ErrPermissionExpansionDenied = errors.New("worker cannot expand its own permissions or grant new tools")
	ErrProductionMutationDenied  = errors.New("worker cannot mutate production without separate explicit owner decision")
	ErrDestinationOutsideGrant   = errors.New("requested target destination is outside allowed grant")
)

type SpecialistProfile struct {
	Role                SpecialistRole `json:"role"`
	Description         string         `json:"description"`
	OutputType          string         `json:"output_type"`
	AllowedTools        []string       `json:"allowed_tools"`
	MaxRetries          int            `json:"max_retries"`
	CanMutateProduction bool           `json:"can_mutate_production"`
	CanGrantTools       bool           `json:"can_grant_tools"`
}

var specialistCatalog = map[SpecialistRole]SpecialistProfile{
	SpecialistResearch: {
		Role:         SpecialistResearch,
		Description:  "Returns cited findings from approved docs and search snippets",
		OutputType:   "cited_findings",
		AllowedTools: []string{"web.search_cited", "docs.read_ref"},
		MaxRetries:   2,
	},
	SpecialistBrowser: {
		Role:         SpecialistBrowser,
		Description:  "Returns observed page state from isolated browser sessions",
		OutputType:   "observed_page_state",
		AllowedTools: []string{"browser.navigate", "browser.measure", "browser.screenshot", "browser.takeover_pause"},
		MaxRetries:   2,
	},
	SpecialistDeveloper: {
		Role:         SpecialistDeveloper,
		Description:  "Returns an isolated patch and failing/passing staging test output",
		OutputType:   "patch_and_tests",
		AllowedTools: []string{"workspace.read_diff", "workspace.patch_isolated", "tests.run_staging"},
		MaxRetries:   2,
	},
	SpecialistVision: {
		Role:         SpecialistVision,
		Description:  "Returns references and crops limited to permitted regions",
		OutputType:   "region_references",
		AllowedTools: []string{"vision.inspect_region", "vision.ocr_crop"},
		MaxRetries:   1,
	},
	SpecialistMemory: {
		Role:         SpecialistMemory,
		Description:  "Returns verified active owner memory records without mutating facts silently",
		OutputType:   "memory_records",
		AllowedTools: []string{"memory.query", "memory.read_version"},
		MaxRetries:   1,
	},
	SpecialistSystem: {
		Role:         SpecialistSystem,
		Description:  "Returns sanitized local diagnostics and host health checks",
		OutputType:   "local_diagnostics",
		AllowedTools: []string{"system.diagnostics", "system.metrics", "system.health_log"},
		MaxRetries:   1,
	},
	SpecialistSecretary: {
		Role:         SpecialistSecretary,
		Description:  "Schedules owner-reviewed commitments and deterministic digests",
		OutputType:   "scheduled_commitments",
		AllowedTools: []string{"reminders.schedule", "digest.draft", "calendar.check"},
		MaxRetries:   1,
	},
	SpecialistReviewer: {
		Role:         SpecialistReviewer,
		Description:  "Runs deterministic verification checks independently over artifacts & test suites",
		OutputType:   "independent_verdict",
		AllowedTools: []string{"review.assert_artifact", "review.run_deterministic_tests"},
		MaxRetries:   1,
	},
}

// GetSpecialistProfile returns the immutable tool allowlist and safety bounds for role.
func GetSpecialistProfile(role SpecialistRole) (SpecialistProfile, bool) {
	p, ok := specialistCatalog[role]
	return p, ok
}

// AllSpecialistProfiles returns all 8 configured specialist profiles cleanly.
func AllSpecialistProfiles() []SpecialistProfile {
	roles := []SpecialistRole{
		SpecialistResearch, SpecialistBrowser, SpecialistDeveloper, SpecialistVision,
		SpecialistMemory, SpecialistSystem, SpecialistSecretary, SpecialistReviewer,
	}
	out := make([]SpecialistProfile, 0, len(roles))
	for _, r := range roles {
		out = append(out, specialistCatalog[r])
	}
	return out
}

type RoleToolCheckRequest struct {
	Role                       SpecialistRole `json:"role"`
	RequestedTool              string         `json:"requested_tool"`
	TargetDestination          string         `json:"target_destination,omitempty"`
	NodeAllowedTools           []string       `json:"node_allowed_tools,omitempty"`
	NodeAllowedDestinations    []string       `json:"node_allowed_destinations,omitempty"`
	ExpandPermissionsRequested bool           `json:"expand_permissions_requested,omitempty"`
	GrantNewToolRequested      bool           `json:"grant_new_tool_requested,omitempty"`
	ProductionDeployRequested  bool           `json:"production_deploy_requested,omitempty"`
	ExplicitOwnerDeployGrant   string         `json:"explicit_owner_deploy_grant,omitempty"`
}

// AuthorizeRoleTool validates role tool allowlists, blocks privilege/tool self-expansion,
// enforces destination bounds, and blocks unapproved production deployment BEFORE execution (P15-01).
func AuthorizeRoleTool(req RoleToolCheckRequest) (SpecialistProfile, error) {
	prof, ok := GetSpecialistProfile(req.Role)
	if !ok {
		return SpecialistProfile{}, fmt.Errorf("%w: %q", ErrUnknownSpecialistRole, req.Role)
	}
	if req.ExpandPermissionsRequested || req.GrantNewToolRequested {
		return prof, ErrPermissionExpansionDenied
	}
	if req.ProductionDeployRequested && strings.TrimSpace(req.ExplicitOwnerDeployGrant) == "" {
		return prof, ErrProductionMutationDenied
	}

	tool := strings.TrimSpace(req.RequestedTool)
	if tool == "" || !slices.Contains(prof.AllowedTools, tool) {
		return prof, fmt.Errorf("%w: role %s attempted %q (allowed=%v)", ErrToolOutsideRoleGrant, req.Role, tool, prof.AllowedTools)
	}
	if len(req.NodeAllowedTools) > 0 && !slices.Contains(req.NodeAllowedTools, tool) {
		return prof, fmt.Errorf("%w: %q not granted on work node", ErrToolOutsideRoleGrant, tool)
	}

	dest := strings.TrimSpace(req.TargetDestination)
	if dest != "" && len(req.NodeAllowedDestinations) > 0 {
		cleanDest := filepath.Clean(dest)
		if strings.Contains(dest, "..") || strings.ContainsRune(dest, '\x00') {
			return prof, fmt.Errorf("%w: unsafe destination %q", ErrDestinationOutsideGrant, dest)
		}
		matched := false
		for _, allowed := range req.NodeAllowedDestinations {
			cleanAllowed := filepath.Clean(allowed)
			if cleanDest == cleanAllowed || strings.HasPrefix(cleanDest, cleanAllowed+string(filepath.Separator)) || dest == allowed {
				matched = true
				break
			}
		}
		if !matched {
			return prof, fmt.Errorf("%w: %q not in %v", ErrDestinationOutsideGrant, dest, req.NodeAllowedDestinations)
		}
	}
	return prof, nil
}
