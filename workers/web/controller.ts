import { assertObservable, maskedFrame } from "./observation.ts";
import { existsSync, mkdtempSync, readdirSync, rmSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { chromium, type BrowserContext, type Page, type Route } from "playwright-core";
import { BrowserTakeoverGuard, isSensitiveFieldHint } from "./takeover.ts";

export interface BrowserSessionOptions {
  /** Exact HTTP(S) origins (scheme + host + port) explicitly pinned for local test preview fixtures. */
  allowLoopbackOrigins?: string[];
  /** Override executable path; otherwise probes FRIDAY_CHROMIUM_PATH & Playwright cache. */
  executablePath?: string;
  /** Viewport dimensions applied before initial navigation (default 1440x900). */
  viewport?: { width: number; height: number };
  /** Navigation timeout in milliseconds (default 15_000). */
  timeoutMs?: number;
}

export interface ElementRefEntry {
  ref: string;
  generation: number;
  role: string;
  label: string;
  tag: string;
  inputType: string;
  autocomplete: string;
  nameAttr: string;
}

export interface ViewportMeasurement {
  widthPx: number;
  heightPx: number;
  scrollWidth: number;
  innerWidth: number;
  overflowPx: number;
  fontsReadyStatus: string;
  offender?: string;
}

export type ModelBrowserAction =
  | { type: "navigate"; url: string; actionToken?: string }
  | { type: "click_ref"; ref: string; actionToken?: string }
  | { type: "fill_ref"; ref: string; value: string; actionToken?: string }
  | { type: "snapshot"; actionToken?: string }
  | { type: "eval"; script: string; actionToken?: string };

const METADATA_HOSTS = new Set([
  "169.254.169.254",
  "metadata.google.internal",
  "metadata.goog",
]);

function isPrivateOrLoopbackHost(hostname: string): { privateIp: boolean; loopback: boolean; metadata: boolean } {
  const host = hostname.toLowerCase().replace(/^\[|\]$/g, "");
  if (METADATA_HOSTS.has(host)) {
    return { privateIp: true, loopback: false, metadata: true };
  }
  if (host === "localhost" || host === "127.0.0.1" || host === "::1" || host.endsWith(".localhost")) {
    return { privateIp: true, loopback: true, metadata: false };
  }
  if (host.startsWith("127.")) {
    return { privateIp: true, loopback: true, metadata: false };
  }
  if (host.startsWith("::ffff:")) {
    return isPrivateOrLoopbackHost(host.slice(7));
  }
  // Literal IPv4 private / link-local / CGNAT blocks
  const ipv4 = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(host);
  if (ipv4) {
    const a = Number(ipv4[1]);
    const b = Number(ipv4[2]);
    if (a === 0 || a === 10) return { privateIp: true, loopback: false, metadata: false };
    if (a === 172 && b >= 16 && b <= 31) return { privateIp: true, loopback: false, metadata: false };
    if (a === 192 && b === 168) return { privateIp: true, loopback: false, metadata: false };
    if (a === 169 && b === 254) return { privateIp: true, loopback: false, metadata: true };
    if (a === 100 && b >= 64 && b <= 127) return { privateIp: true, loopback: false, metadata: false };
  }
  // Unique-local or link-local IPv6
  if (host.startsWith("fc") || host.startsWith("fd") || host.startsWith("fe80:")) {
    return { privateIp: true, loopback: false, metadata: false };
  }
  if (host.endsWith(".internal") || host.endsWith(".local")) {
    return { privateIp: true, loopback: false, metadata: false };
  }
  return { privateIp: false, loopback: false, metadata: false };
}

/**
 * Blocks file://, javascript://, cloud metadata endpoints, RFC1918 networks, and loopback URLs
 * unless an exact pinned origin (scheme+host+port) is explicitly allowlisted for fixture preview.
 */
export function assertAllowedDestination(rawUrl: string, allowLoopbackOrigins: string[] = []): URL {
  let parsed: URL;
  try {
    parsed = new URL(rawUrl);
  } catch {
    throw new Error(`SSRF_BLOCKED_INVALID_URL: malformed URL "${rawUrl}"`);
  }
  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
    throw new Error(`SSRF_BLOCKED_SCHEME: scheme "${parsed.protocol}" is forbidden`);
  }
  const hostClass = isPrivateOrLoopbackHost(parsed.hostname);
  if (hostClass.metadata) {
    throw new Error(`SSRF_BLOCKED_METADATA: access to metadata host "${parsed.hostname}" is forbidden`);
  }
  if (hostClass.privateIp) {
    if (hostClass.loopback && allowLoopbackOrigins.includes(parsed.origin)) {
      return parsed;
    }
    throw new Error(`SSRF_BLOCKED_PRIVATE_NETWORK: access to "${parsed.origin}" is forbidden`);
  }
  return parsed;
}

export function resolveChromiumExecutable(explicit?: string): string {
  const candidates: Array<string | undefined> = [
    explicit,
    process.env.FRIDAY_CHROMIUM_PATH,
  ];
  try {
    candidates.push(chromium.executablePath());
  } catch {
    // ignore if playwright cannot resolve default path
  }
  const cacheRoots = [
    process.env.PLAYWRIGHT_BROWSERS_PATH,
    "/opt/friday/.playwright-browsers",
    process.env.HOME ? path.join(process.env.HOME, ".cache", "ms-playwright") : undefined,
    "/home/ajay/.cache/ms-playwright",
    "/root/.cache/ms-playwright",
  ];
  for (const root of cacheRoots) {
    if (!root || !existsSync(root)) continue;
    try {
      const entries = readdirSync(root);
      for (const name of entries) {
        if (name.startsWith("chromium-") || name.startsWith("chromium_headless_shell-")) {
          candidates.push(
            path.join(root, name, "chrome-linux64", "chrome"),
            path.join(root, name, "chrome-linux", "chrome"),
            path.join(root, name, "chrome-headless-shell-linux64", "chrome-headless-shell")
          );
        }
      }
    } catch {
      // ignore unreadable dirs
    }
  }
  candidates.push("/usr/bin/chromium", "/usr/bin/chromium-browser", "/usr/bin/google-chrome");
  for (const candidate of candidates) {
    if (candidate && candidate.trim() && existsSync(candidate)) {
      return candidate;
    }
  }
  throw new Error("CHROMIUM_NOT_FOUND: set FRIDAY_CHROMIUM_PATH or install Playwright Chromium");
}

/**
 * Runs an isolated headless Chromium session in fresh temporary profile and download dirs
 * with network-level SSRF interception, generation-scoped locator refs, and takeover guards.
 */
export class IsolatedBrowserSession {
  readonly takeover = new BrowserTakeoverGuard();
  private readonly allowLoopbackOrigins: string[];
  private readonly profileDir: string;
  private readonly downloadDir: string;
  private readonly timeoutMs: number;
  private context: BrowserContext | null = null;
  private page: Page | null = null;
  private refs = new Map<string, ElementRefEntry>();
  private navGeneration = 0;
  private readonly opts: BrowserSessionOptions;

  constructor(opts: BrowserSessionOptions = {}) {
    this.opts = opts;
    this.allowLoopbackOrigins = [...(opts.allowLoopbackOrigins ?? [])];
    this.timeoutMs = opts.timeoutMs ?? 15_000;
    this.profileDir = mkdtempSync(path.join(os.tmpdir(), "friday-browser-profile-"));
    this.downloadDir = mkdtempSync(path.join(os.tmpdir(), "friday-browser-dl-"));
  }

  getIsolationDirs(): { profileDir: string; downloadDir: string } {
    return { profileDir: this.profileDir, downloadDir: this.downloadDir };
  }

  async launch(): Promise<void> {
    if (this.context) {
      return;
    }
    const executablePath = resolveChromiumExecutable(this.opts.executablePath);
    const launchArgs = [
      "--disable-background-networking",
      "--disable-extensions",
      "--disable-sync",
      "--no-first-run",
      "--no-sandbox",
    ];
    this.context = await chromium.launchPersistentContext(this.profileDir, {
      executablePath,
      headless: true,
      downloadsPath: this.downloadDir,
      args: launchArgs,
      viewport: this.opts.viewport ?? { width: 1440, height: 900 },
      acceptDownloads: true,
      ignoreHTTPSErrors: false,
    });

    // Enforce SSRF & private-network destination checks on every network request/subresource/redirect.
    await this.context.route("**/*", async (route: Route) => {
      const url = route.request().url();
      try {
        assertAllowedDestination(url, this.allowLoopbackOrigins);
        await route.continue();
      } catch {
        await route.abort("blockedbyclient");
      }
    });

    this.page = this.context.pages()[0] ?? (await this.context.newPage());
    this.page.setDefaultTimeout(this.timeoutMs);
  }

  private requirePage(): Page {
    if (!this.page) {
      throw new Error("BROWSER_NOT_LAUNCHED: call launch() first");
    }
    return this.page;
  }

  async navigate(rawUrl: string): Promise<{ finalUrl: string; title: string; refs: ElementRefEntry[] }> {
    const target = assertAllowedDestination(rawUrl, this.allowLoopbackOrigins);
    if (this.takeover.isPausedOrStopped()) {
      throw new Error("TAKEOVER_ACTIVE: cannot navigate while session is paused or stopped");
    }
    const page = this.requirePage();
    const response = await page.goto(target.toString(), { waitUntil: "load" });
    if (!response?.ok()) throw new Error("Page unavailable");
    await page.evaluate(() => document.fonts.ready);

    const actual = new URL(page.url());
    if (actual.origin !== target.origin && !this.allowLoopbackOrigins.includes(actual.origin)) {
      this.takeover.pauseForTakeover("UNEXPECTED_CROSS_ORIGIN_REDIRECT", actual.toString());
      throw new Error(`UNEXPECTED_REDIRECT: ${target.origin} redirected to ${actual.origin}`);
    }

    const refs = await this.refreshInteractiveRefs();
    return {
      finalUrl: page.url(),
      title: await page.title(),
      refs,
    };
  }

  /**
   * Resolves short-lived interactive refs fresh after every navigation; old refs become invalid.
   */
  async refreshInteractiveRefs(): Promise<ElementRefEntry[]> {
    const page = this.requirePage();
    this.navGeneration += 1;
    const gen = this.navGeneration;
    this.refs.clear();

    const discovered = await page.evaluate(() => {
      const nodes = Array.from(
        document.querySelectorAll("button, a[href], input, select, textarea, [role='button'], [role='link']")
      );
      return nodes.slice(0, 64).map((el) => {
        const htmlEl = el as HTMLElement;
        const inputEl = el as HTMLInputElement;
        const tag = el.tagName.toLowerCase();
        const role =
          el.getAttribute("role") ||
          (tag === "a" ? "link" : tag === "button" ? "button" : tag === "input" ? inputEl.type || "textbox" : tag);
        const label =
          el.getAttribute("aria-label") ||
          htmlEl.innerText?.trim() ||
          inputEl.placeholder ||
          inputEl.name ||
          el.id ||
          tag;
        return {
          tag,
          role,
          label: label.slice(0, 80),
          inputType: inputEl.type || "",
          autocomplete: el.getAttribute("autocomplete") || "",
          nameAttr: el.getAttribute("name") || el.id || "",
        };
      });
    });

    const out: ElementRefEntry[] = [];
    discovered.forEach((item, idx) => {
      const ref = `ref_g${gen}_${idx + 1}`;
      const entry: ElementRefEntry = { ref, generation: gen, ...item };
      this.refs.set(ref, entry);
      out.push(entry);
    });
    return out;
  }

  /**
   * Executes only strongly typed actions; strictly rejects arbitrary model JS evaluation.
   */
  async executeModelAction(action: ModelBrowserAction): Promise<unknown> {
    if (action.type === "eval") {
      throw new Error("FORBIDDEN_ARBITRARY_EVAL: model-supplied JS eval is strictly prohibited");
    }
    this.takeover.enqueueOrValidateAction({
      id: `act-${Date.now()}`,
      kind: action.type,
      ref: "ref" in action ? action.ref : undefined,
      url: action.type === "navigate" ? action.url : undefined,
      actionToken: action.actionToken,
    });
    const pending = this.takeover.consumeQueuedActions();
    if (pending.length === 0) {
      throw new Error("TAKEOVER_PAUSED: action discarded by takeover guard");
    }

    const page = this.requirePage();
    switch (action.type) {
      case "navigate":
        return this.navigate(action.url);
      case "snapshot": {
        if (this.takeover.isSnapshotSuspended()) {
          return { captured: false, suspended: true, imagePng: null };
        }
        const buf = await page.screenshot({ type: "png", fullPage: false });
        return { captured: true, suspended: false, imagePng: buf };
      }
      case "click_ref": {
        const entry = this.refs.get(action.ref);
        if (!entry || entry.generation !== this.navGeneration) {
          throw new Error(`STALE_LOCATOR_REF: ref "${action.ref}" is missing or expired`);
        }
        const locator = page.locator(entry.tag).filter({ hasText: entry.label }).first();
        await locator.click();
        return { clicked: entry.ref };
      }
      case "fill_ref": {
        const entry = this.refs.get(action.ref);
        if (!entry || entry.generation !== this.navGeneration) {
          throw new Error(`STALE_LOCATOR_REF: ref "${action.ref}" is missing or expired`);
        }
        const hint = {
          type: entry.inputType,
          name: entry.nameAttr,
          autocomplete: entry.autocomplete,
          originUrl: page.url(),
        };
        if (isSensitiveFieldHint(hint)) {
          this.takeover.onSensitiveInputFocus(hint);
          throw new Error("TAKEOVER_PAUSED_SENSITIVE_FIELD: automated fill blocked on login/password field");
        }
        const selector = entry.nameAttr ? `${entry.tag}[name="${entry.nameAttr}"]` : entry.tag;
        await page.locator(selector).first().fill(action.value);
        return { filled: entry.ref };
      }
    }
  }

  async measurePublicViewport(width: number): Promise<ViewportMeasurement> {
    const page = this.requirePage();
    await assertObservable(page);
    const sample = await this.measureViewport(width);
    await assertObservable(page);
    if (sample.overflowPx > 0) {
      sample.offender = await page.evaluate(() => {
        let right = innerWidth;
        let tag = "";
        for (const node of document.body.querySelectorAll("*")) {
          const rect = node.getBoundingClientRect();
          if (rect.right > right && rect.width && rect.height) {
            right = rect.right;
            tag = node.localName + " (right edge " + Math.round(right) + "px)";
          }
        }
        return tag;
      });
    }
    return sample;
  }

  async maskedViewport(): Promise<string> {
    if (this.takeover.isSnapshotSuspended()) throw new Error("Observation suspended");
    return maskedFrame(this.requirePage(), 78);
  }

  async measureViewport(widthPx: number, heightPx = 800): Promise<ViewportMeasurement> {
    const page = this.requirePage();
    await page.setViewportSize({ width: widthPx, height: heightPx });
    await page.evaluate(() => document.fonts.ready);
    const metrics = await page.evaluate(() => ({
      scrollWidth: document.documentElement.scrollWidth,
      innerWidth: window.innerWidth,
      fontsReadyStatus: document.fonts.status,
    }));
    const overflowPx = Math.max(0, metrics.scrollWidth - metrics.innerWidth);
    return {
      widthPx,
      heightPx,
      scrollWidth: metrics.scrollWidth,
      innerWidth: metrics.innerWidth,
      overflowPx,
      fontsReadyStatus: metrics.fontsReadyStatus,
    };
  }

  async captureViewportScreenshot(): Promise<Buffer | null> {
    if (this.takeover.isSnapshotSuspended()) {
      return null;
    }
    const page = this.requirePage();
    return await page.screenshot({ type: "png", fullPage: false });
  }

  async readUntrustedPageText(): Promise<string> {
    const page = this.requirePage();
    return await page.evaluate(() => document.body?.innerText ?? "");
  }

  async close(): Promise<void> {
    try {
      await this.context?.close();
    } catch {
      // ignore close errors during cleanup
    }
    this.page = null;
    this.context = null;
    rmSync(this.profileDir, { recursive: true, force: true });
    rmSync(this.downloadDir, { recursive: true, force: true });
  }
}
