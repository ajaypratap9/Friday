package recipes

import (
	"context"
	"github.com/ajay/friday/internal/tools"
)

type EvidenceInput struct {
	ToolID    string `json:"tool_id"`
	Digest    string `json:"approved_digest"`
	Directory string `json:"directory"`
}

func (s *Service) CompileEvidence(ctx context.Context, owner string, in EvidenceInput) (RecipeRecord, error) {
	if err := tools.NewService(s.store).EvidenceGrant(ctx, owner, in.ToolID, in.Directory, in.Digest); err != nil {
		return RecipeRecord{}, err
	}
	return s.CreateOrUpdateRecipe(ctx, CreateRecipeInput{
		Owner: owner, Name: "Public evidence board", AllowedOutputDir: in.Directory, PreviewOnly: true,
		Steps: []RecipeStep{{StepIndex: 1, AppLabel: "Studio", ControlLabel: "Evidence", Operation: tools.EvidenceOperation,
			SemanticLocator: "studio.evidence", Expectation: "Group original sources and flag counterevidence",
			Params: map[string]string{"tool_id": in.ToolID, "digest": in.Digest}}},
	})
}

func (s *Service) checkEvidence(ctx context.Context, r RecipeRecord, target string) (bool, error) {
	for _, step := range r.Steps {
		if step.Operation != tools.EvidenceOperation {
			continue
		}
		if len(r.Steps) != 1 || !r.PreviewOnly || r.DestinationURI != "" {
			return true, ErrInvalidRecipeSpec
		}
		return true, tools.NewService(s.store).EvidenceGrant(ctx, r.Owner, step.Params["tool_id"], target, step.Params["digest"])
	}
	return false, nil
}
