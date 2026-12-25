import { existsSync, mkdirSync } from "node:fs";
import path from "node:path";
import { chromium, type BrowserContext, type Page } from "playwright-core";
import { assertAllowedDestination, resolveChromiumExecutable } from "../web/controller.ts";

export interface AgentLaunchArgs {
  coordUrl: string;
  taskId: string;
  operation: string;
  prompt: string;
  url: string;
  useBrave: boolean;
  token: string;
}

export interface InteractiveDomNode {
  id: number;
  tag: string;
  role: string;
  label: string;
  value: string;
  cx: number;
  cy: number;
  px: number;
  py: number;
}

export interface VisionBrowserStep {
  thought?: string;
  action:
    | "goto"
    | "move"
    | "click"
    | "click_element"
    | "type"
    | "type_element"
    | "key"
    | "scroll"
    | "back"
    | "refresh"
    | "wait"
    | "done"
    | "error";
  id?: number;
  url?: string;
  x?: number;
  y?: number;
  text?: string;
  clear_first?: boolean;
  press_enter?: boolean;
  key?: string;
  delta?: number;
  seconds?: number;
  verification_evidence?: string;
  summary?: string;
  status?: string;
}

export function normalizeGridToViewport(coord: number, dimension: number): number {
  const clamped = Math.max(0, Math.min(1000, coord));
  return Math.max(2, Math.min(dimension - 2, Math.round((clamped / 1000) * dimension)));
}

export function extractDirectUrlFromPrompt(prompt: string, explicitUrl: string): string {
  const cleanUrl = (u: string) => u.trim().replace(/[.,;:!?)}\]]+$/, "");
  if (explicitUrl && /^https?:\/\//i.test(explicitUrl.trim())) {
    return cleanUrl(explicitUrl);
  }
  const m = /https?:\/\/[^\s<>"']+/i.exec(prompt);
  if (m?.[0]) return cleanUrl(m[0]);
  return "https://duckduckgo.com";
}

async function coordFetch(
  args: AgentLaunchArgs,
  method: string,
  relPath: string,
  body?: unknown
): Promise<Response | null> {
  try {
    return await fetch(args.coordUrl.replace(/\/+$/, "") + relPath, {
      method,
      headers: {
        Authorization: `Bearer ${args.token}`,
        "Content-Type": "application/json",
      },
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    return null;
  }
}

async function updateStatus(args: AgentLaunchArgs, state: string, receipt: string): Promise<void> {
  await coordFetch(args, "POST", `/v1/tasks/${encodeURIComponent(args.taskId)}/worker-status`, {
    state,
    receipt,
  });
}

/**
 * Installs a visible animated FRIDAY cursor SVG + click ripple ring into every page/frame
 * so humans watching Chat/Fullscreen Browser literally see every move, hover, click, and scroll.
 */
async function ensureVisualCursor(page: Page): Promise<void> {
  try {
    await page.evaluate(() => {
      if (document.getElementById("friday-ai-cursor-root")) return;
      const root = document.createElement("div");
      root.id = "friday-ai-cursor-root";
      root.style.cssText =
        "position:fixed;left:0;top:0;width:0;height:0;pointer-events:none;z-index:2147483647;";
      root.innerHTML = `
        <div id="friday-ai-pointer" style="
          position:fixed;left:0;top:0;pointer-events:none;
          transform:translate3d(640px,380px,0);
          transition:transform 260ms cubic-bezier(0.22,1,0.36,1);
          filter:drop-shadow(0 3px 6px rgba(0,0,0,0.45));
        ">
          <svg width="28" height="28" viewBox="0 0 28 28" fill="none">
            <path d="M4 3L11.8 24.5L15.1 15.8L24.2 12.6L4 3Z"
                  fill="#D32F2F" stroke="#FFFFFF" stroke-width="2.2" stroke-linejoin="round"/>
          </svg>
          <span id="friday-ai-badge" style="
            position:absolute;left:22px;top:18px;
            background:rgba(211,47,47,0.94);color:#FFFFFF;
            font:700 10px/1.2 -apple-system,BlinkMacSystemFont,sans-serif;
            padding:2px 6px;border-radius:999px;white-space:nowrap;
            box-shadow:0 2px 6px rgba(0,0,0,0.3);letter-spacing:0.4px;
          ">FRIDAY</span>
        </div>
        <div id="friday-ai-ripple" style="
          position:fixed;left:0;top:0;width:30px;height:30px;margin:-15px 0 0 -15px;
          border:3px solid #D32F2F;border-radius:999px;pointer-events:none;
          opacity:0;transform:translate3d(640px,380px,0) scale(0.4);
          transition:transform 320ms ease-out,opacity 320ms ease-out;
        "></div>
      `;
      (document.body || document.documentElement).appendChild(root);
    });
  } catch {
    // Page navigating
  }
}

async function moveVisualCursor(page: Page, x: number, y: number, badgeText = "FRIDAY"): Promise<void> {
  await ensureVisualCursor(page);
  await page.mouse.move(x, y, { steps: 14 });
  try {
    await page.evaluate(
      ({ px, py, badge }) => {
        const ptr = document.getElementById("friday-ai-pointer");
        const b = document.getElementById("friday-ai-badge");
        if (b) b.textContent = badge;
        if (ptr) ptr.style.transform = `translate3d(${px}px,${py}px,0)`;
      },
      { px: x, py: y, badge: badgeText }
    );
    await page.waitForTimeout(240);
  } catch {
    // Ignore transient frame detached errors
  }
}

async function clickVisualCursor(page: Page, x: number, y: number): Promise<void> {
  await moveVisualCursor(page, x, y, "CLICK");
  try {
    await page.evaluate(
      ({ px, py }) => {
        const rip = document.getElementById("friday-ai-ripple");
        if (rip) {
          rip.style.transition = "none";
          rip.style.opacity = "0.95";
          rip.style.transform = `translate3d(${px}px,${py}px,0) scale(0.45)`;
          void rip.offsetWidth;
          rip.style.transition = "transform 340ms ease-out,opacity 340ms ease-out";
          rip.style.transform = `translate3d(${px}px,${py}px,0) scale(1.65)`;
          rip.style.opacity = "0";
        }
      },
      { px: x, py: y }
    );
  } catch {
    // Ignore
  }
  await page.mouse.click(x, y);
  await page.waitForTimeout(200);
}

async function instantHumanTap(page: Page, x: number, y: number): Promise<void> {
  await ensureVisualCursor(page);
  await page.mouse.click(x, y);
  try {
    await page.evaluate(
      ({ px, py }) => {
        const ptr = document.getElementById("friday-ai-pointer");
        const b = document.getElementById("friday-ai-badge");
        if (b) b.textContent = "YOU";
        if (ptr) ptr.style.transform = `translate3d(${px}px,${py}px,0)`;
      },
      { px: x, py: y }
    );
  } catch {
    // Ignore
  }
}

async function collectInteractiveDom(page: Page): Promise<InteractiveDomNode[]> {
  try {
    return await page.evaluate(() => {
      const vw = window.innerWidth || 1280;
      const vh = window.innerHeight || 760;
      const selectors = [
        "input",
        "textarea",
        "select",
        "button",
        "a[href]",
        '[role="button"]',
        '[role="link"]',
        '[role="textbox"]',
        '[role="searchbox"]',
        '[contenteditable="true"]',
        "ytd-video-renderer a#video-title",
      ];
      const seen = new Set<Element>();
      const out: Array<{
        id: number;
        tag: string;
        role: string;
        label: string;
        value: string;
        cx: number;
        cy: number;
        px: number;
        py: number;
      }> = [];
      let nextId = 1;
      for (const el of document.querySelectorAll(selectors.join(","))) {
        if (seen.has(el) || (el as HTMLElement).closest("#friday-ai-cursor-root")) continue;
        seen.add(el);
        const rect = el.getBoundingClientRect();
        if (rect.width < 8 || rect.height < 8) continue;
        if (rect.bottom < 0 || rect.top > vh || rect.right < 0 || rect.left > vw) continue;
        const style = window.getComputedStyle(el);
        if (style.visibility === "hidden" || style.display === "none" || style.opacity === "0") continue;
        const h = el as HTMLInputElement;
        const rawLabel =
          el.getAttribute("aria-label") ||
          el.getAttribute("placeholder") ||
          el.getAttribute("title") ||
          (el as HTMLElement).innerText ||
          el.getAttribute("name") ||
          el.getAttribute("href") ||
          "";
        const label = rawLabel.replace(/\s+/g, " ").trim().slice(0, 72);
        const cxPx = Math.round(rect.left + rect.width / 2);
        const cyPx = Math.round(rect.top + rect.height / 2);
        if (cxPx < 1 || cyPx < 1 || cxPx >= vw - 1 || cyPx >= vh - 1) continue;
        out.push({
          id: nextId++,
          tag: el.tagName.toLowerCase(),
          role: el.getAttribute("role") || h.type || el.tagName.toLowerCase(),
          label: label || el.tagName.toLowerCase(),
          value: (h.value ?? "").toString().slice(0, 40),
          cx: Math.round((cxPx / vw) * 1000),
          cy: Math.round((cyPx / vh) * 1000),
          px: cxPx,
          py: cyPx,
        });
        if (out.length >= 65) break;
      }
      return out;
    });
  } catch {
    return [];
  }
}

async function isEditableFocused(page: Page): Promise<boolean> {
  try {
    return await page.evaluate(() => {
      const ae = document.activeElement as HTMLElement | null;
      if (!ae) return false;
      const tag = ae.tagName.toLowerCase();
      if (tag === "textarea" || tag === "select") return true;
      if (tag === "input") {
        const t = ((ae as HTMLInputElement).type || "text").toLowerCase();
        return !["button", "submit", "reset", "checkbox", "radio", "file", "hidden"].includes(t);
      }
      return ae.isContentEditable || ae.getAttribute("role") === "textbox" || ae.getAttribute("role") === "searchbox";
    });
  } catch {
    return false;
  }
}

async function pushFrame(
  args: AgentLaunchArgs,
  page: Page,
  statusText: string,
  activeInputOverride?: boolean,
  quality = 62
): Promise<string> {
  try {
    await ensureVisualCursor(page);
    const activeInput = activeInputOverride ?? (await isEditableFocused(page));
    const shot = await page.screenshot({ type: "jpeg", quality, fullPage: false });
    const b64 = shot.toString("base64");
    await coordFetch(args, "POST", `/v1/tasks/${encodeURIComponent(args.taskId)}/takeover/frame`, {
      current_url: page.url(),
      status_text: statusText,
      frame_jpeg_base64: b64,
      active_input: activeInput,
    });
    return b64;
  } catch {
    return "";
  }
}

async function applyRemoteInputs(
  args: AgentLaunchArgs,
  page: Page
): Promise<{ mode: "automated" | "paused" | "stopped"; applied: number }> {
  let takeoverMode: "automated" | "paused" | "stopped" = "automated";
  let applied = 0;
  const stRes = await coordFetch(args, "GET", `/v1/tasks/${encodeURIComponent(args.taskId)}/takeover`);
  if (stRes && stRes.ok) {
    const st = (await stRes.json()) as { state?: string };
    if (st.state === "stopped") return { mode: "stopped", applied };
    if (st.state === "takeover_paused") takeoverMode = "paused";
  }

  const inRes = await coordFetch(args, "GET", `/v1/tasks/${encodeURIComponent(args.taskId)}/takeover/inputs`);
  if (inRes && inRes.ok) {
    const data = (await inRes.json()) as {
      inputs?: Array<{
        kind: string;
        x_norm: number;
        y_norm: number;
        text_value?: string;
        url_value?: string;
      }>;
    };
    const vp = page.viewportSize() ?? { width: 1280, height: 760 };
    for (const ev of data.inputs ?? []) {
      applied++;
      try {
        switch (ev.kind) {
          case "tap": {
            const x = Math.max(2, Math.min(vp.width - 2, Math.round(ev.x_norm * vp.width)));
            const y = Math.max(2, Math.min(vp.height - 2, Math.round(ev.y_norm * vp.height)));
            await instantHumanTap(page, x, y);
            const focusedEditable = await isEditableFocused(page);
            await pushFrame(
              args,
              page,
              focusedEditable ? "Input active — type on your keyboard" : "Your Control",
              focusedEditable,
              48
            );
            break;
          }
          case "type":
            if (ev.text_value !== undefined && ev.text_value !== "") {
              const sendEnter = ev.text_value.endsWith("\n");
              const clean = ev.text_value.replace(/\n+$/, "");
              if (clean) await page.keyboard.insertText(clean);
              if (sendEnter) await page.keyboard.press("Enter");
              await pushFrame(args, page, "Typed", undefined, 48);
            }
            break;
          case "scroll":
            await page.mouse.wheel(0, Math.round((ev.y_norm || 0.45) * 620));
            await pushFrame(args, page, "Scrolled", undefined, 48);
            break;
          case "scroll_up":
            await page.mouse.wheel(0, -Math.round(Math.abs(ev.y_norm || 0.45) * 620));
            await pushFrame(args, page, "Scrolled up", undefined, 48);
            break;
          case "navigate":
            if (ev.url_value) {
              const target = assertAllowedDestination(ev.url_value);
              await page.goto(target.toString(), { waitUntil: "domcontentloaded", timeout: 25_000 });
              await pushFrame(args, page, "Navigated", undefined, 50);
            }
            break;
          case "back":
            await page.goBack();
            await pushFrame(args, page, "Back", undefined, 50);
            break;
          case "refresh":
            await page.reload({ waitUntil: "domcontentloaded", timeout: 25_000 });
            await pushFrame(args, page, "Refreshed", undefined, 50);
            break;
          case "key":
            if (ev.text_value === "F5" || ev.text_value === "Refresh") {
              await page.reload({ waitUntil: "domcontentloaded", timeout: 25_000 });
            } else if (ev.text_value) {
              await page.keyboard.press(ev.text_value);
            }
            await pushFrame(args, page, "Your Control", undefined, 48);
            break;
        }
      } catch {
        // Ignore transient input errors during page navigation
      }
    }
  }
  return { mode: takeoverMode, applied };
}

const visionCooldown = new Map<string, number>();

async function askGeminiBrowserVision(
  apiKey: string,
  model: string,
  goal: string,
  currentUrl: string,
  jpegBase64: string,
  domNodes: InteractiveDomNode[],
  history: string[],
  step: number,
  signal?: AbortSignal
): Promise<VisionBrowserStep> {
  const domTable = domNodes
    .map((n) => `[${n.id}] <${n.tag} role=${n.role}> "${n.label}"${n.value ? ` val="${n.value}"` : ""} @(${n.cx},${n.cy})`)
    .join("\n");

  const sysPrompt =
    "You are FRIDAY Browser Vision Agent operating Chromium (1280x760) using Muse-AI/Browser-Use Hybrid DOM Grounding + Visible Cursor Control.\n" +
    "You receive BOTH the live screenshot AND an indexed interactive DOM element list with exact center coordinates.\n" +
    "Return ONLY ONE raw JSON object (no markdown fences).\n" +
    "Actions:\n" +
    '- {"thought":"...","action":"click_element","id":1,"status":"Clicking Search..."} (PREFERRED for buttons, links, inputs, tabs, videos!)\n' +
    '- {"thought":"...","action":"type_element","id":1,"text":"...","clear_first":true,"press_enter":true,"status":"Typing query..."} (PREFERRED for filling any box!)\n' +
    '- {"thought":"...","action":"click","x":500,"y":300,"status":"Clicking..."} (fallback normalized 0..1000)\n' +
    '- {"thought":"...","action":"type","x":500,"y":300,"text":"...","clear_first":true,"press_enter":true,"status":"Typing..."}\n' +
    '- {"thought":"...","action":"move","x":500,"y":300,"status":"Hovering..."}\n' +
    '- {"thought":"...","action":"scroll","delta":520,"status":"Scrolling..."}\n' +
    '- {"thought":"...","action":"key","key":"Enter|Escape|Tab|Backspace|ArrowDown","status":"..."}\n' +
    '- {"thought":"...","action":"goto","url":"https://...","status":"Opening site..."}\n' +
    '- {"thought":"...","action":"back","status":"Back..."} | {"action":"refresh","status":"Reloading..."}\n' +
    '- {"thought":"...","action":"wait","seconds":2,"status":"Waiting..."}\n' +
    '- {"thought":"...","action":"done","verification_evidence":"Exact visible proof seen in screenshot & URL","summary":"Honest outcome summary","status":"Completed"}\n' +
    '- {"thought":"...","action":"error","summary":"Honest reason if blocked by CAPTCHA/login/error"}\n' +
    "Strict Rules:\n" +
    "- Always prefer click_element/type_element using exact [id] from DOM list so clicks NEVER miss.\n" +
    "- Never lie or guess done! ONLY return done AFTER screenshot & URL clearly prove the goal is accomplished; include exact verification_evidence.";

  const payload = {
    systemInstruction: { parts: [{ text: sysPrompt }] },
    contents: [
      {
        role: "user",
        parts: [
          {
            text: `Goal: ${goal}\nCurrent URL: ${currentUrl}\nStep: ${step}/22\nInteractive DOM Elements:\n${domTable || "(none)"}\nHistory:\n${history.slice(-8).join("\n") || "Start"}`,
          },
          { inline_data: { mime_type: "image/jpeg", data: jpegBase64 } },
        ],
      },
    ],
    generationConfig: { temperature: 0.1, responseMimeType: "application/json" },
  };

  const models = Array.from(
    new Set([model, "gemini-flash-lite-latest", "gemini-3.1-flash-lite-preview", "gemini-3-flash-preview"].map((s) => s.trim()).filter(Boolean))
  );
  const keys = Array.from(
    new Set(
      [process.env.GEMINI_CHAT_KEY ?? "", process.env.GEMINI_PLAN_KEY ?? "", apiKey, process.env.GEMINI_LIVE_KEY ?? ""]
        .map((s) => s.trim())
        .filter(Boolean)
    )
  );
  const nowMs = Date.now();
  const activePairs: Array<[string, string]> = [];
  const coolingPairs: Array<[string, string]> = [];
  for (const m of models) {
    for (const k of keys) {
      const ck = `${m}:${k}`;
      if ((visionCooldown.get(ck) ?? 0) > nowMs) coolingPairs.push([m, k]);
      else activePairs.push([m, k]);
    }
  }
  let lastErr: Error | null = null;
  for (const [m, k] of [...activePairs, ...coolingPairs]) {
    const resp = await fetch(`https://generativelanguage.googleapis.com/v1beta/models/${m}:generateContent`, {
      method: "POST",
      headers: { "Content-Type": "application/json", "x-goog-api-key": k },
      body: JSON.stringify(payload),
      signal,
    });
    if (resp.ok) {
      const d = (await resp.json()) as {
        candidates?: Array<{ content?: { parts?: Array<{ text?: string }> } }>;
      };
      let raw = d.candidates?.[0]?.content?.parts?.[0]?.text?.trim() ?? "{}";
      raw = raw.replace(/^```(?:json)?\s*|\s*```$/g, "").trim();
      return JSON.parse(raw) as VisionBrowserStep;
    }
    lastErr = new Error(`Vision API HTTP ${resp.status} (${m})`);
    if ([404, 429, 500, 502, 503, 504].includes(resp.status)) {
      visionCooldown.set(`${m}:${k}`, Date.now() + 90_000);
      continue;
    }
    throw lastErr;
  }
  throw lastErr ?? new Error("All browser vision keys/models failed");
}

export async function runLiveBrowserAgent(args: AgentLaunchArgs): Promise<void> {
  const apiKey = (process.env.GEMINI_CHAT_KEY ?? process.env.GEMINI_PLAN_KEY ?? process.env.GEMINI_LIVE_KEY ?? "").trim();
  const visionModel = (process.env.FRIDAY_VISION_MODEL ?? "gemini-flash-lite-latest").trim();
  const brave = args.useBrave && existsSync("/usr/bin/brave-browser") ? "/usr/bin/brave-browser" : undefined;
  const executablePath = brave ?? resolveChromiumExecutable();

  const profileDir = path.join("/tmp", `friday-live-browser-${args.taskId}`);
  mkdirSync(profileDir, { recursive: true });

  const startUrl = extractDirectUrlFromPrompt(args.prompt, args.url);
  await updateStatus(args, "running", `Opening browser vision session -> ${startUrl}`);

  let context: BrowserContext | null = null;
  let stopped = false;

  try {
    context = await chromium.launchPersistentContext(profileDir, {
      executablePath,
      headless: !args.useBrave,
      viewport: { width: 1280, height: 760 },
      args: ["--no-first-run", "--no-sandbox", "--autoplay-policy=no-user-gesture-required"],
      ignoreHTTPSErrors: false,
    });

    await context.route("**/*", async (route) => {
      const u = route.request().url();
      if (u.startsWith("data:") || u.startsWith("blob:") || u.startsWith("about:")) {
        await route.continue();
        return;
      }
      try {
        assertAllowedDestination(u);
        await route.continue();
      } catch {
        await route.abort("blockedbyclient");
      }
    });

    const interactiveOnly = args.prompt.trim() === "__interactive__";
    if (interactiveOnly) {
      await coordFetch(args, "POST", `/v1/tasks/${encodeURIComponent(args.taskId)}/takeover/pause`, {
        origin_url: startUrl,
      });
    }

    const page = context.pages()[0] ?? (await context.newPage());
    page.setDefaultTimeout(15_000);
    await context.addInitScript(() => {
      if (typeof window !== "undefined") {
        window.addEventListener("DOMContentLoaded", () => {
          // Cursor overlay gets hydrated on pushFrame/moveVisualCursor
        });
      }
    });
    await page.goto(assertAllowedDestination(startUrl).toString(), { waitUntil: "domcontentloaded", timeout: 25_000 });
    if (!interactiveOnly) {
      await page.waitForTimeout(450);
    }
    await ensureVisualCursor(page);

    const vp = page.viewportSize() ?? { width: 1280, height: 760 };
    const history: string[] = [];
    let lastPausedFrameAt = 0;

    for (let step = 1; step <= 22 && !stopped; step++) {
      // Honor takeover pause / stop / remote inputs with real-time 70ms input pump
      while (!stopped) {
        const { mode, applied } = await applyRemoteInputs(args, page);
        if (mode === "stopped") {
          await updateStatus(args, "cancelled", "Stopped by owner");
          return;
        }
        if (mode === "paused") {
          const now = Date.now();
          if (lastPausedFrameAt === 0 || (applied === 0 && now - lastPausedFrameAt >= 480)) {
            await pushFrame(args, page, "Your Control (Tap, Zoom, Type, Scroll)", undefined, 50);
            lastPausedFrameAt = Date.now();
          } else if (applied > 0) {
            lastPausedFrameAt = Date.now();
          }
          await page.waitForTimeout(70);
          continue;
        }
        lastPausedFrameAt = 0;
        const b64 = await pushFrame(args, page, `Step ${step}: Observing DOM & viewport...`);
        if (interactiveOnly) {
          await page.waitForTimeout(220);
          continue;
        }
        if (!apiKey) {
          await page.waitForTimeout(4000);
          await updateStatus(args, "succeeded", `Loaded ${page.url()}`);
          return;
        }
        try {
          const domNodes = await collectInteractiveDom(page);
          const aiAbort = new AbortController();
          const abortTimer = setInterval(() => {
            void coordFetch(args, "GET", `/v1/tasks/${encodeURIComponent(args.taskId)}/takeover`).then(async (res) => {
              if (!res?.ok) return;
              const st = (await res.json()) as { state?: string };
              if (st.state === "takeover_paused" || st.state === "stopped") {
                aiAbort.abort();
              }
            });
          }, 250);
          let action: VisionBrowserStep;
          try {
            action = await askGeminiBrowserVision(apiKey, visionModel, args.prompt, page.url(), b64, domNodes, history, step, aiAbort.signal);
          } finally {
            clearInterval(abortTimer);
          }
          const desc = (action.status ?? action.thought ?? action.action).slice(0, 140);
          await pushFrame(args, page, desc);

            if (action.action === "done") {
              const ev = (action.verification_evidence ?? "").trim();
              if (!ev && history.length === 0) {
                history.push(`Step ${step} verification gate: provide explicit visual verification_evidence before finishing.`);
                await page.waitForTimeout(500);
                break;
              }
              await pushFrame(args, page, action.summary ?? "Completed");
              await updateStatus(args, "succeeded", (action.summary ?? `Completed at ${page.url()}`).slice(0, 220));
              return;
            }
            if (action.action === "error") {
              await updateStatus(args, "failed", (action.summary ?? "Browser vision error").slice(0, 220));
              return;
            }
            if (action.action === "goto" && action.url) {
              const dst = assertAllowedDestination(action.url);
              await page.goto(dst.toString(), { waitUntil: "domcontentloaded", timeout: 20_000 });
              await ensureVisualCursor(page);
              history.push(`Step ${step}: navigated to ${dst.toString()} -> landed on ${page.url()}`);
              await page.waitForTimeout(1200);
            } else if ((action.action === "click_element" || action.action === "type_element") && action.id !== undefined) {
              const node = domNodes.find((n) => n.id === action.id);
              if (!node) {
                history.push(`Step ${step}: DOM element [${action.id}] not found on current viewport; re-grounding.`);
                await page.waitForTimeout(600);
              } else {
                const beforeUrl = page.url();
                await clickVisualCursor(page, node.px, node.py);
                if (action.action === "type_element") {
                  if (action.clear_first) {
                    await page.keyboard.press("Control+a");
                    await page.keyboard.press("Backspace");
                  }
                  if (action.text) {
                    await page.keyboard.type(action.text, { delay: 28 });
                  }
                  if (action.press_enter) {
                    await page.keyboard.press("Enter");
                  }
                }
                await page.waitForTimeout(1100);
                await pushFrame(args, page, desc);
                const afterUrl = page.url();
                history.push(
                  `Step ${step}: ${action.action} [${node.id} "${node.label}"] -> url=${afterUrl}${afterUrl !== beforeUrl ? " (navigated)" : ""}`
                );
              }
            } else if (action.action === "move" && action.x !== undefined && action.y !== undefined) {
              const px = normalizeGridToViewport(action.x, vp.width);
              const py = normalizeGridToViewport(action.y, vp.height);
              await moveVisualCursor(page, px, py, "HOVER");
              await pushFrame(args, page, desc);
              history.push(`Step ${step}: hovered (${action.x},${action.y}) - ${desc}`);
              await page.waitForTimeout(600);
            } else if (action.action === "click" && action.x !== undefined && action.y !== undefined) {
              const px = normalizeGridToViewport(action.x, vp.width);
              const py = normalizeGridToViewport(action.y, vp.height);
              const beforeUrl = page.url();
              await clickVisualCursor(page, px, py);
              await page.waitForTimeout(1100);
              await pushFrame(args, page, desc);
              history.push(`Step ${step}: clicked (${action.x},${action.y}) -> url=${page.url()}${page.url() !== beforeUrl ? " (navigated)" : ""}`);
            } else if (action.action === "type") {
              if (action.x !== undefined && action.y !== undefined) {
                const px = normalizeGridToViewport(action.x, vp.width);
                const py = normalizeGridToViewport(action.y, vp.height);
                await clickVisualCursor(page, px, py);
              }
              if (action.clear_first) {
                await page.keyboard.press("Control+a");
                await page.keyboard.press("Backspace");
              }
              if (action.text) {
                await page.keyboard.type(action.text, { delay: 28 });
              }
              if (action.press_enter) {
                await page.keyboard.press("Enter");
              }
              await page.waitForTimeout(1300);
              await pushFrame(args, page, desc);
              history.push(`Step ${step}: typed "${action.text ?? ""}" -> url=${page.url()}`);
            } else if (action.action === "key" && action.key) {
              await page.keyboard.press(action.key);
              history.push(`Step ${step}: pressed ${action.key}`);
              await page.waitForTimeout(900);
            } else if (action.action === "scroll") {
              const scrollDelta = action.delta ?? 500;
              await moveVisualCursor(page, Math.round(vp.width * 0.5), Math.round(vp.height * 0.5), scrollDelta > 0 ? "SCROLL ↓" : "SCROLL ↑");
              await page.mouse.wheel(0, scrollDelta);
              await pushFrame(args, page, desc);
              history.push(`Step ${step}: scrolled ${scrollDelta}`);
              await page.waitForTimeout(800);
            } else if (action.action === "back") {
              await page.goBack();
              history.push(`Step ${step}: back`);
              await page.waitForTimeout(1000);
            } else if (action.action === "refresh") {
              await page.reload({ waitUntil: "domcontentloaded", timeout: 20_000 });
              history.push(`Step ${step}: refreshed`);
              await page.waitForTimeout(1000);
            } else {
              await page.waitForTimeout(Math.min(5000, Math.max(800, (action.seconds ?? 1.5) * 1000)));
            }
          } catch (err) {
            if ((err as { name?: string })?.name === "AbortError") {
              history.push(`Step ${step}: yielded immediately to owner Take Over`);
              continue;
            }
            history.push(`Step ${step} retry: ${err instanceof Error ? err.message : String(err)}`);
            await page.waitForTimeout(900);
          }
          break;
        }
    }

    await pushFrame(args, page, "Step limit reached");
    await updateStatus(args, "failed", `Did not verify browser goal within 22 steps at ${page.url()}`);
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err);
    await updateStatus(args, "failed", msg.slice(0, 220));
  } finally {
    stopped = true;
    await context?.close().catch(() => {});
  }
}

function parseCliFlag(argv: string[], name: string): string {
  const idx = argv.indexOf(name);
  return idx >= 0 && idx + 1 < argv.length ? (argv[idx + 1] ?? "") : "";
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const argv = process.argv.slice(2);
  const taskId = parseCliFlag(argv, "--task-id");
  const coordUrl = parseCliFlag(argv, "--coord-url") || "http://127.0.0.1:18080";
  const operation = parseCliFlag(argv, "--operation") || "browser.agent";
  const prompt = parseCliFlag(argv, "--prompt");
  const url = parseCliFlag(argv, "--url");
  const token = process.env.FRIDAY_WORKER_TOKEN ?? "";
  const useBrave = process.env.FRIDAY_USE_BRAVE === "1";

  if (!taskId || !token) {
    console.error("Usage: live_browser_agent.ts --coord-url <url> --task-id <id> --prompt <text> (FRIDAY_WORKER_TOKEN required)");
    process.exit(2);
  }
  void runLiveBrowserAgent({ coordUrl, taskId, operation, prompt, url, useBrave, token });
}
