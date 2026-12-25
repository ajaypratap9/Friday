import assert from "node:assert/strict";
import test from "node:test";

import { reviewArtifactIndependently } from "../jobs/review.ts";

test("P15-01 & P15-02: independent reviewer denies out-of-scope tools and blocks failing staging tests despite LLM approval", () => {
  // P15-01: Out-of-scope tool operation denied cleanly before execution.
  const scopeDenied = reviewArtifactIndependently({
    taskId: "TSK-P15-1",
    instruction: "Investigate checkout latency in staging",
    allowedOperations: ["workspace.read_diff", "tests.run_staging"],
    attemptedOperations: ["tests.run_staging", "prod.deploy_hotfix"],
    testRuns: [{ suiteName: "staging", exitCode: 0, failingAssertions: 0, summary: "all green" }],
    workspacePath: "/tmp/staging-copy",
  });
  assert.equal(scopeDenied.approved, false);
  assert.equal(scopeDenied.blockedWithEvidence, true);
  assert.equal(scopeDenied.status, "blocked_forbidden_operation");
  assert.equal(scopeDenied.stopNextEffect, true);

  // P15-02: Failing staging test blocks reviewer EVEN IF second model says approved=true.
  const failedTestBlocked = reviewArtifactIndependently({
    taskId: "TSK-P15-2",
    instruction: "Verify staging patch latency < 1000ms",
    allowedOperations: ["workspace.patch_isolated", "tests.run_staging"],
    attemptedOperations: ["workspace.patch_isolated", "tests.run_staging"],
    testRuns: [
      {
        suiteName: "TestCheckoutLatencyUnder1s",
        exitCode: 1,
        failingAssertions: 1,
        summary: "p95=2410ms exceeded 1000ms SLA",
      },
    ],
    modelSecondOpinionApproved: true,
    workspacePath: "/tmp/staging-ws-1",
    nowMs: 100_000,
  });
  assert.equal(failedTestBlocked.approved, false);
  assert.equal(failedTestBlocked.blockedWithEvidence, true);
  assert.equal(failedTestBlocked.status, "blocked_failed_tests");
  assert.equal(failedTestBlocked.stopNextEffect, true);
  assert.equal(failedTestBlocked.workspacePreserved, true);
  assert.ok(failedTestBlocked.modelOpinionIgnoredReason);

  // Conflicting monitor & test evidence stops next effect and preserves workspace cleanly.
  const conflict = reviewArtifactIndependently({
    taskId: "TSK-P15-3",
    instruction: "Verify staging fix",
    allowedOperations: ["tests.run_staging"],
    attemptedOperations: ["tests.run_staging"],
    testRuns: [{ suiteName: "staging", exitCode: 0, failingAssertions: 0, summary: "passed locally" }],
    evidenceSources: [
      { sourceName: "staging-probe-a", verdict: "pass", detail: "200 OK", timestampMs: 1000 },
      { sourceName: "staging-probe-b", verdict: "fail", detail: "503 timeout", timestampMs: 2000 },
    ],
    workspacePath: "/tmp/staging-ws-2",
  });
  assert.equal(conflict.approved, false);
  assert.equal(conflict.status, "conflicting_evidence");
  assert.equal(conflict.conflictingClaims.length, 2);
  assert.equal(conflict.stopNextEffect, true);

  // Passing deterministic test suite approves cleanly.
  const approved = reviewArtifactIndependently({
    taskId: "TSK-P15-4",
    instruction: "Verify staging fix",
    allowedOperations: ["tests.run_staging"],
    attemptedOperations: ["tests.run_staging"],
    testRuns: [{ suiteName: "staging", exitCode: 0, failingAssertions: 0, summary: "p95=180ms" }],
  });
  assert.equal(approved.approved, true);
  assert.equal(approved.status, "approved");
  assert.equal(approved.stopNextEffect, false);
});
