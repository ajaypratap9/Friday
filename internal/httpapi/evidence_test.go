package httpapi_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ajay/friday/internal/recipes"
	"github.com/ajay/friday/internal/tools"
)

func TestEvidenceLifecycle(t *testing.T) {
	srv, _, _ := setupHTTPTest(t)
	send := func(method, path string, in any, code int, out any) {
		t.Helper()
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		res := httptest.NewRecorder()
		srv.ServeHTTP(res, authedReq(method, path, body))
		if res.Code != code {
			t.Fatalf("%s returned %d %s", path, res.Code, res.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(res.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	m := tools.EvidenceSkill{Repository: "https://github.com/example/fixture", License: "MIT",
		Commit: strings.Repeat("a", 40), Directory: "/jobs/board", Files: map[string]string{"SKILL.md": strings.Repeat("e", 64), "bin/run.sh": strings.Repeat("a", 64)}}
	send("POST", "/v1/tools/evidence", m, 400, nil)
	delete(m.Files, "bin/run.sh")
	var tool tools.ToolRecord
	send("POST", "/v1/tools/evidence", m, 201, &tool)
	input := recipes.EvidenceInput{ToolID: tool.ToolID, Digest: tool.ReviewDigest, Directory: m.Directory}
	send("POST", "/v1/recipes/evidence", input, 403, nil)
	toolPath := "/v1/tools/" + tool.ToolID
	send("POST", toolPath+"/approve", map[string]string{"review_digest": tool.ReviewDigest}, 200, nil)
	var rec recipes.RecipeRecord
	send("POST", "/v1/recipes/evidence", input, 201, &rec)
	path := "/v1/recipes/" + rec.RecipeID
	send("POST", path+"/review", map[string]string{"review_digest": rec.ReviewDigest}, 200, &rec)
	dry := recipes.DryRunInput{SampleInputsPresent: true, OutputDir: m.Directory}
	var result recipes.DryRunOutcome
	send("POST", path+"/dry-run", dry, 200, &result)
	if !result.Passed {
		t.Fatal(result)
	}
	send("POST", path+"/schedule", map[string]int{"version": 1}, 200, nil)
	run := recipes.ExecuteRecipeInput{ExpectedGrant: rec.ApprovedGrantDigest, TargetOutputDir: m.Directory, Sources: []tools.PublicSource{
		{URL: "https://example.org/copy", Original: "https://example.org/post", Day: "2026-01-05", Position: "support"},
		{URL: "https://example.org/post", Original: "https://example.org/source", Day: "2026-01-02", Position: "support"},
		{URL: "https://example.org/source", Original: "https://example.org/source", Day: "2026-01-01", Position: "support"},
		{URL: "https://example.com/response", Original: "https://example.com/response", Day: "2026-01-06", Position: "counter", Watch: true},
	}}
	var out recipes.ExecutionOutcome
	send("POST", path+"/execute", run, 200, &out)
	b := out.Board
	if b == nil || len(b.ByOriginal) != 2 || len(b.ByOriginal["https://example.org/source"]) != 3 || len(b.Watchlist) != 1 || len(b.Counterarguments) != 1 || b.Timeline[0].Day != "2026-01-01" {
		t.Fatal(b)
	}
	send("DELETE", toolPath, nil, 200, nil)
	send("POST", path+"/execute", run, 409, nil)
	send("POST", path+"/dry-run", dry, 200, &result)
	if result.Passed || result.FailureCode != "SKILL_REVOKED" {
		t.Fatal(result)
	}
	send("POST", "/v1/recipes/evidence", input, 403, nil)
}
