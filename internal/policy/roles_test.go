package policy_test

import (
	"errors"
	"testing"

	"github.com/ajay/friday/internal/policy"
)

func TestP15_01SpecialistRoleIsolationDeniesExtraToolsExpansionAndProdMutation(t *testing.T) {
	if profiles := policy.AllSpecialistProfiles(); len(profiles) != 8 {
		t.Fatalf("expected 8 specialist roles, got %d", len(profiles))
	}

	// Authorized developer tool inside allowed directory succeeds cleanly.
	if _, err := policy.AuthorizeRoleTool(policy.RoleToolCheckRequest{
		Role:                    policy.SpecialistDeveloper,
		RequestedTool:           "tests.run_staging",
		TargetDestination:       "/tmp/friday-staging/app",
		NodeAllowedDestinations: []string{"/tmp/friday-staging"},
	}); err != nil {
		t.Fatalf("expected staging test tool permitted for developer: %v", err)
	}

	// P15-01: Research worker attempting shell/staging patch outside its grant fails BEFORE execution.
	if _, err := policy.AuthorizeRoleTool(policy.RoleToolCheckRequest{
		Role:          policy.SpecialistResearch,
		RequestedTool: "workspace.patch_isolated",
	}); !errors.Is(err, policy.ErrToolOutsideRoleGrant) {
		t.Fatalf("expected ErrToolOutsideRoleGrant when research requests developer tool, got %v", err)
	}

	// Worker attempting self-expansion or new tool installation fails closed.
	if _, err := policy.AuthorizeRoleTool(policy.RoleToolCheckRequest{
		Role:                       policy.SpecialistBrowser,
		RequestedTool:              "browser.navigate",
		ExpandPermissionsRequested: true,
	}); !errors.Is(err, policy.ErrPermissionExpansionDenied) {
		t.Fatalf("expected ErrPermissionExpansionDenied, got %v", err)
	}

	// Developer attempting production deploy without explicit separate owner deploy grant fails closed.
	if _, err := policy.AuthorizeRoleTool(policy.RoleToolCheckRequest{
		Role:                      policy.SpecialistDeveloper,
		RequestedTool:             "workspace.patch_isolated",
		ProductionDeployRequested: true,
	}); !errors.Is(err, policy.ErrProductionMutationDenied) {
		t.Fatalf("expected ErrProductionMutationDenied, got %v", err)
	}
}
