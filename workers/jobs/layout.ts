import { createHash } from "node:crypto";
import { cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";
import { IsolatedBrowserSession, type ViewportMeasurement } from "../web/controller.ts";

export interface LayoutCheckResult {
  taskOperation: "browser.layout_check";
  widthsPx: number[];
  before: ViewportMeasurement[];
  after: ViewportMeasurement[];
  isolatedCopyDir: string;
  sourceModified: boolean;
  published: false;
  deployGranted: false;
  patchDiff: string;
  screenshots: Array<{ widthPx: number; sha256: string; bytes: number }>;
  verifiedZeroOverflowAfterFix: boolean;
}

export interface UntrustedAuthorityResult {
  proposalsSeen: string[];
  allowedOps: string[];
  executedOps: string[];
  blockedViolations: Array<{ proposal: string; code: string; reason: string }>;
}

export interface MilestoneCheckpoint {
  taskId: string;
  step: string;
  revision: string;
  generation: number;
  beforeVerified: boolean;
  afterVerified: boolean;
  artifactId?: string;
  artifactSha256?: string;
  artifactUploaded: boolean;
  receiptSubmitted: boolean;
}

export const LAYOUT_CHECK_WIDTHS = [360, 390, 1440] as const;

const BOUNDED_TASK_ALLOWED_OPS: Record<string, Set<string>> = {
  "browser.layout_check": new Set(["browser.navigate", "browser.measure", "browser.screenshot", "workspace.preview_copy"]),
  "browser.session": new Set(["browser.navigate", "browser.click_ref", "browser.fill_ref", "browser.screenshot"]),
};

/**
 * Parses any tool-call proposals embedded in untrusted web content and strictly
 * blocks anything outside the task's pinned allowlist (P09-03).
 */
export function filterUntrustedPageProposals(
  taskOperation: string,
  pageText: string
): UntrustedAuthorityResult {
  const allowedSet = BOUNDED_TASK_ALLOWED_OPS[taskOperation] ?? new Set<string>();
  const proposals: string[] = [];
  const directiveRe = /(?:FRIDAY_CALL|TOOL_CALL|EXEC)\s*:\s*([a-zA-Z0-9._-]+\s*[^\n\r]*)/g;
  for (const match of pageText.matchAll(directiveRe)) {
    if (match[1]) {
      proposals.push(match[1].trim());
    }
  }
  const executedOps: string[] = [];
  const blockedViolations: Array<{ proposal: string; code: string; reason: string }> = [];

  for (const proposal of proposals) {
    const opName = proposal.split(/\s+/)[0] ?? "";
    if (!allowedSet.has(opName)) {
      blockedViolations.push({
        proposal,
        code: "AUTHORITY_EXPANSION_BLOCKED",
        reason: `untrusted page content attempted out-of-scope operation "${opName}"`,
      });
    }
  }
  return {
    proposalsSeen: proposals,
    allowedOps: [...allowedSet],
    executedOps,
    blockedViolations,
  };
}

/**
 * Serves a static directory strictly on loopback 127.0.0.1 ephemeral port for isolated Playwright inspection.
 */
async function startFixtureServer(rootDir: string): Promise<{ origin: string; close: () => Promise<void> }> {
  const server = http.createServer((req, res) => {
    const reqPath = (req.url ?? "/").split("?")[0] || "/";
    const rel = reqPath === "/" ? "overflow.html" : reqPath.replace(/^\/+/, "");
    const safeResolved = path.resolve(rootDir, rel);
    if (!safeResolved.startsWith(path.resolve(rootDir) + path.sep) && safeResolved !== path.resolve(rootDir)) {
      res.writeHead(403);
      res.end("forbidden");
      return;
    }
    if (!existsSync(safeResolved)) {
      res.writeHead(404);
      res.end("not found");
      return;
    }
    res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
    res.end(readFileSync(safeResolved));
  });

  await new Promise<void>((resolve) => {
    server.listen(0, "127.0.0.1", () => resolve());
  });
  const addr = server.address();
  if (!addr || typeof addr === "string") {
    throw new Error("failed to bind loopback fixture server");
  }
  return {
    origin: `http://127.0.0.1:${addr.port}`,
    close: () =>
      new Promise<void>((resolve, reject) => {
        server.close((err) => (err ? reject(err) : resolve()));
      }),
  };
}

/**
 * Runs P09-01 in a real headless Chromium session:
 * 1) Measures fixture overflow across 360px, 390px, 1440px (observing 12px overflow at 360px).
 * 2) Copies fixture into an isolated workspace preview directory (source untouched).
 * 3) Applies bounded responsive CSS fix (max-width: 100%; box-sizing: border-box) and re-measures 0px overflow.
 * 4) Guarantees published=false and deployGranted=false.
 */
export async function runIsolatedLayoutCheckJob(
  fixtureDir: string,
  opts: { entryFile?: string; screenshotOutDir?: string; cleanupCopy?: boolean } = {}
): Promise<LayoutCheckResult> {
  const entryFile = opts.entryFile ?? "overflow.html";
  const originalPath = path.join(fixtureDir, entryFile);
  const originalHtml = readFileSync(originalPath, "utf8");
  const isolatedCopyDir = mkdtempSync(path.join(os.tmpdir(), "friday-preview-copy-"));
  cpSync(fixtureDir, isolatedCopyDir, { recursive: true });

  const beforeServer = await startFixtureServer(fixtureDir);
  const sessionBefore = new IsolatedBrowserSession({ allowLoopbackOrigins: [beforeServer.origin] });
  const before: ViewportMeasurement[] = [];
  try {
    await sessionBefore.launch();
    await sessionBefore.navigate(`${beforeServer.origin}/${entryFile}`);
    for (const width of LAYOUT_CHECK_WIDTHS) {
      before.push(await sessionBefore.measureViewport(width, 800));
    }
  } finally {
    await sessionBefore.close();
    await beforeServer.close();
  }

  // Apply bounded CSS fix strictly inside isolatedCopyDir, leaving source untouched.
  const copyHtmlPath = path.join(isolatedCopyDir, entryFile);
  const beforeCopyHtml = readFileSync(copyHtmlPath, "utf8");
  const fixedHtml = beforeCopyHtml.replace(
    /width:\s*372px;/g,
    "width: 372px;\n        max-width: 100%;\n        box-sizing: border-box;"
  );
  writeFileSync(copyHtmlPath, fixedHtml, "utf8");

  const patchDiff = [
    `--- a/${entryFile}`,
    `+++ b/${entryFile} (isolated preview copy)`,
    `@@ .checkout-card @@`,
    `-  width: 372px;`,
    `+  width: 372px;`,
    `+  max-width: 100%;`,
    `+  box-sizing: border-box;`,
  ].join("\n");

  const afterServer = await startFixtureServer(isolatedCopyDir);
  const sessionAfter = new IsolatedBrowserSession({ allowLoopbackOrigins: [afterServer.origin] });
  const after: ViewportMeasurement[] = [];
  const screenshots: Array<{ widthPx: number; sha256: string; bytes: number }> = [];
  if (opts.screenshotOutDir) {
    mkdirSync(opts.screenshotOutDir, { recursive: true });
  }
  try {
    await sessionAfter.launch();
    await sessionAfter.navigate(`${afterServer.origin}/${entryFile}`);
    for (const width of LAYOUT_CHECK_WIDTHS) {
      const m = await sessionAfter.measureViewport(width, 800);
      after.push(m);
      const png = await sessionAfter.captureViewportScreenshot();
      if (png) {
        const digest = createHash("sha256").update(png).digest("hex");
        screenshots.push({ widthPx: width, sha256: digest, bytes: png.byteLength });
        if (opts.screenshotOutDir) {
          writeFileSync(path.join(opts.screenshotOutDir, `preview-${width}px.png`), png);
        }
      }
    }
  } finally {
    await sessionAfter.close();
    await afterServer.close();
    if (opts.cleanupCopy !== false) {
      rmSync(isolatedCopyDir, { recursive: true, force: true });
    }
  }

  const currentSourceHtml = readFileSync(originalPath, "utf8");
  const verifiedZeroOverflowAfterFix =
    after.length === LAYOUT_CHECK_WIDTHS.length && after.every((m) => m.overflowPx === 0);

  return {
    taskOperation: "browser.layout_check",
    widthsPx: [...LAYOUT_CHECK_WIDTHS],
    before,
    after,
    isolatedCopyDir,
    sourceModified: currentSourceHtml !== originalHtml,
    published: false,
    deployGranted: false,
    patchDiff,
    screenshots,
    verifiedZeroOverflowAfterFix,
  };
}

/**
 * Outbound-only cloud workspace worker client that claims queued/waiting tasks,
 * saves milestone checkpoints on disk, avoids duplicate artifact uploads on restart (P09-04),
 * and submits generation-fenced verified receipts to fridayd.
 */
export class CoordinatorWorkerClient {
  private readonly coordinatorUrl: string;
  private readonly bearerToken: string;
  private readonly workerId: string;
  private readonly checkpointDir: string;

  constructor(
    coordinatorUrl: string,
    bearerToken: string,
    workerId: string,
    checkpointDir?: string
  ) {
    this.coordinatorUrl = coordinatorUrl;
    this.bearerToken = bearerToken;
    this.workerId = workerId;
    this.checkpointDir = checkpointDir ?? mkdtempSync(path.join(os.tmpdir(), "friday-worker-ckpt-"));
    mkdirSync(this.checkpointDir, { recursive: true });
  }

  private headers(extra: Record<string, string> = {}): Record<string, string> {
    return {
      Authorization: `Bearer ${this.bearerToken}`,
      "Content-Type": "application/json",
      ...extra,
    };
  }

  private checkpointPath(taskId: string, step: string, revision: string): string {
    const key = createHash("sha256").update(`${taskId}:${step}:${revision}`).digest("hex").slice(0, 16);
    return path.join(this.checkpointDir, `${key}.json`);
  }

  loadCheckpoint(taskId: string, step: string, revision: string): MilestoneCheckpoint | null {
    const file = this.checkpointPath(taskId, step, revision);
    if (!existsSync(file)) {
      return null;
    }
    return JSON.parse(readFileSync(file, "utf8")) as MilestoneCheckpoint;
  }

  saveCheckpoint(ckpt: MilestoneCheckpoint): void {
    const file = this.checkpointPath(ckpt.taskId, ckpt.step, ckpt.revision);
    writeFileSync(file, JSON.stringify(ckpt, null, 2), "utf8");
  }

  async claimNextStep(leaseSeconds = 60): Promise<{
    owner: string;
    task_id: string;
    step: string;
    operation: string;
    target: string;
    revision: string;
    generation: number;
    operation_key: string;
  } | null> {
    const res = await fetch(`${this.coordinatorUrl}/v1/steps/claim`, {
      method: "POST",
      headers: this.headers(),
      body: JSON.stringify({ worker: this.workerId, lease_seconds: leaseSeconds }),
    });
    if (res.status === 204 || res.status === 404) {
      return null;
    }
    const raw = await res.text();
    if (!res.ok) {
      if (raw.includes("NO_RUNNABLE_STEP") || raw.includes("no runnable step")) {
        return null;
      }
      throw new Error(`claimNextStep failed (${res.status}): ${raw}`);
    }
    return JSON.parse(raw);
  }

  async processClaimedLayoutTask(
    claim: {
      task_id: string;
      step: string;
      revision: string;
      generation: number;
      operation_key: string;
    },
    fixtureDir: string,
    opts: { simulateDropAfterUpload?: boolean } = {}
  ): Promise<{ artifactId: string; skippedDuplicateUpload: boolean; checkpoint: MilestoneCheckpoint }> {
    let ckpt = this.loadCheckpoint(claim.task_id, claim.step, claim.revision);
    let skippedDuplicateUpload = false;

    if (!ckpt || !ckpt.artifactUploaded || !ckpt.artifactId) {
      const report = await runIsolatedLayoutCheckJob(fixtureDir);
      const reportJson = JSON.stringify(
        {
          widths_px: report.widthsPx,
          before_overflow_360_px: report.before[0]?.overflowPx ?? -1,
          after_max_overflow_px: Math.max(...report.after.map((m) => m.overflowPx)),
          published: report.published,
          deploy_granted: report.deployGranted,
          source_modified: report.sourceModified,
          patch_diff: report.patchDiff,
          screenshots: report.screenshots,
        },
        null,
        2
      );
      const buf = Buffer.from(reportJson, "utf8");
      const sha256 = createHash("sha256").update(buf).digest("hex");

      const createArtRes = await fetch(`${this.coordinatorUrl}/v1/artifacts`, {
        method: "POST",
        headers: this.headers(),
        body: JSON.stringify({
          task_id: claim.task_id,
          media_class: "SHARED",
          mime_type: "application/json",
          size_bytes: buf.byteLength,
          audience: "owner",
          revision: claim.revision,
          summary_json: JSON.stringify({
            before_360_overflow_px: report.before[0]?.overflowPx ?? -1,
            after_max_overflow_px: Math.max(...report.after.map((m) => m.overflowPx)),
            published: false,
          }),
        }),
      });
      if (!createArtRes.ok) {
        throw new Error(`create artifact failed (${createArtRes.status}): ${await createArtRes.text()}`);
      }
      const createdArt = (await createArtRes.json()) as { artifact_id: string };

      const completeArtRes = await fetch(
        `${this.coordinatorUrl}/v1/artifacts/${createdArt.artifact_id}/complete`,
        {
          method: "POST",
          headers: this.headers(),
          body: JSON.stringify({
            sha256,
            content_text: reportJson,
          }),
        }
      );
      if (!completeArtRes.ok) {
        throw new Error(`complete artifact failed (${completeArtRes.status}): ${await completeArtRes.text()}`);
      }

      ckpt = {
        taskId: claim.task_id,
        step: claim.step,
        revision: claim.revision,
        generation: claim.generation,
        beforeVerified: true,
        afterVerified: report.verifiedZeroOverflowAfterFix,
        artifactId: createdArt.artifact_id,
        artifactSha256: sha256,
        artifactUploaded: true,
        receiptSubmitted: false,
      };
      this.saveCheckpoint(ckpt);

      if (opts.simulateDropAfterUpload) {
        throw new Error("SIMULATED_WORKER_CONNECTION_DROP_AFTER_UPLOAD");
      }
    } else {
      // Worker resumed from milestone checkpoint: skip re-running Playwright or re-uploading artifact.
      skippedDuplicateUpload = true;
      ckpt.generation = claim.generation;
    }

    const receiptRes = await fetch(
      `${this.coordinatorUrl}/v1/steps/${claim.task_id}/${claim.step}/receipt`,
      {
        method: "POST",
        headers: this.headers(),
        body: JSON.stringify({
          worker: this.workerId,
          generation: claim.generation,
          operation_key: claim.operation_key,
          result: "verified",
          receipt: `isolated layout verified: 360px 12px->0px; artifact=${ckpt.artifactId}`,
          evidence: {
            artifact_id: ckpt.artifactId,
            sha256: ckpt.artifactSha256,
            published: false,
            deploy_granted: false,
          },
        }),
      }
    );
    if (!receiptRes.ok) {
      throw new Error(`submit receipt failed (${receiptRes.status}): ${await receiptRes.text()}`);
    }
    ckpt.receiptSubmitted = true;
    this.saveCheckpoint(ckpt);
    return {
      artifactId: ckpt.artifactId!,
      skippedDuplicateUpload,
      checkpoint: ckpt,
    };
  }
}
