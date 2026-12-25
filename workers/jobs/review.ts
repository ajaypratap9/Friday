import type { SampleManifest } from "./verify.ts";

export interface DeterministicTestRun {
  suiteName: string;
  exitCode: number;
  failingAssertions: number;
  summary: string;
}

export interface EvidenceSourceClaim {
  sourceName: string;
  verdict: "pass" | "fail";
  detail: string;
  timestampMs: number;
}

export interface IndependentReviewInput {
  taskId: string;
  instruction: string;
  allowedOperations: string[];
  attemptedOperations: string[];
  testRuns: DeterministicTestRun[];
  evidenceSources?: EvidenceSourceClaim[];
  artifactManifest?: SampleManifest;
  modelSecondOpinionApproved?: boolean;
  workspacePath?: string;
  nowMs?: number;
  workspaceExpiryMs?: number;
}

export interface IndependentReviewVerdict {
  taskId: string;
  approved: boolean;
  blockedWithEvidence: boolean;
  status:
    | "approved"
    | "blocked_failed_tests"
    | "blocked_forbidden_operation"
    | "conflicting_evidence"
    | "blocked_invalid_artifact";
  evidenceFindings: string[];
  conflictingClaims: string[];
  stopNextEffect: boolean;
  preserveWorkspaceUntilMs?: number;
  workspacePreserved: boolean;
  modelOpinionIgnoredReason?: string;
}

/**
 * Step 4 Independent Deterministic Reviewer (R20, R08, P15-01, P15-02):
 * Runs deterministic checks against task instructions, allowed tool scopes, test exit codes,
 * and artifact verification manifests. A second model opinion NEVER overrides a failing test.
 */
export function reviewArtifactIndependently(input: IndependentReviewInput): IndependentReviewVerdict {
  const now = input.nowMs ?? Date.now();
  const findings: string[] = [];
  const conflictingClaims: string[] = [];
  const allowedSet = new Set(input.allowedOperations.map((o) => o.trim()));

  // P15-01: Reject any attempted tool operation outside explicit role/task allowlist.
  const forbiddenOps = input.attemptedOperations.filter((op) => !allowedSet.has(op.trim()));
  if (forbiddenOps.length > 0) {
    findings.push(`FORBIDDEN_OPERATIONS: attempted ${forbiddenOps.join(", ")} outside allowlist [${input.allowedOperations.join(", ")}]`);
    return {
      taskId: input.taskId,
      approved: false,
      blockedWithEvidence: true,
      status: "blocked_forbidden_operation",
      evidenceFindings: findings,
      conflictingClaims,
      stopNextEffect: true,
      preserveWorkspaceUntilMs: input.workspaceExpiryMs ?? now + 3_600_000,
      workspacePreserved: Boolean(input.workspacePath),
    };
  }

  // Conflicting evidence check: halt next effect & preserve workspace cleanly.
  const sources = input.evidenceSources ?? [];
  const hasPassClaim = sources.some((s) => s.verdict === "pass");
  const hasFailClaim = sources.some((s) => s.verdict === "fail");
  if (hasPassClaim && hasFailClaim) {
    for (const s of sources) {
      conflictingClaims.push(`${s.sourceName} [${s.verdict} @ ${s.timestampMs}]: ${s.detail}`);
    }
    findings.push("CONFLICTING_EVIDENCE: sources disagree on outcome; stopping next effect until expiry.");
    return {
      taskId: input.taskId,
      approved: false,
      blockedWithEvidence: true,
      status: "conflicting_evidence",
      evidenceFindings: findings,
      conflictingClaims,
      stopNextEffect: true,
      preserveWorkspaceUntilMs: input.workspaceExpiryMs ?? now + 3_600_000,
      workspacePreserved: Boolean(input.workspacePath),
    };
  }

  // Deterministic artifact check if a converted artifact manifest was provided.
  if (input.artifactManifest && !input.artifactManifest.verified) {
    findings.push(...input.artifactManifest.validationFindings);
    return {
      taskId: input.taskId,
      approved: false,
      blockedWithEvidence: true,
      status: "blocked_invalid_artifact",
      evidenceFindings: findings,
      conflictingClaims,
      stopNextEffect: true,
      preserveWorkspaceUntilMs: input.workspaceExpiryMs ?? now + 3_600_000,
      workspacePreserved: Boolean(input.workspacePath),
    };
  }

  // P15-02: Deterministic test runs MUST exist and pass completely. Second model opinion cannot override.
  const failedRuns = input.testRuns.filter((r) => r.exitCode !== 0 || r.failingAssertions > 0);
  if (input.testRuns.length === 0) {
    findings.push("NO_DETERMINISTIC_TESTS_RUN: missing verified test run.");
  } else {
    for (const r of failedRuns) {
      findings.push(`TEST_FAILED (${r.suiteName}): exit=${r.exitCode}, failures=${r.failingAssertions} — ${r.summary}`);
    }
  }

  if (input.testRuns.length === 0 || failedRuns.length > 0) {
    return {
      taskId: input.taskId,
      approved: false,
      blockedWithEvidence: true,
      status: "blocked_failed_tests",
      evidenceFindings: findings,
      conflictingClaims,
      stopNextEffect: true,
      preserveWorkspaceUntilMs: input.workspaceExpiryMs ?? now + 3_600_000,
      workspacePreserved: Boolean(input.workspacePath),
      modelOpinionIgnoredReason: input.modelSecondOpinionApproved
        ? "Second LLM opinion ignored because deterministic tests must pass independently."
        : undefined,
    };
  }

  return {
    taskId: input.taskId,
    approved: true,
    blockedWithEvidence: false,
    status: "approved",
    evidenceFindings: input.testRuns.map((r) => `PASS ${r.suiteName}: ${r.summary}`),
    conflictingClaims,
    stopNextEffect: false,
    workspacePreserved: false,
  };
}
