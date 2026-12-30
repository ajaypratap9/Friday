import { assertObservable, editableSelector, maskedFrame, PrivatePage, publicGoal, publicOrigin } from "../web/observation.ts";
import { existsSync, mkdirSync } from "node:fs";
import path from "node:path";
import { chromium, type BrowserContext, type Page } from "playwright-core";
import { CheckpointStop, layoutWidths, runLayout, visibleEvidence, type Saved } from "../web/continuity.ts";
import { IsolatedBrowserSession, assertAllowedDestination, resolveChromiumExecutable } from "../web/controller.ts";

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
      signal: AbortSignal.timeout(8000),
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

async function checkpoint(args: AgentLaunchArgs, op: string, fields: Record<string, unknown> = {}): Promise<Saved> {
  const res = await coordFetch(args, "POST", `/v1/tasks/${encodeURIComponent(args.taskId)}/checkpoint`, {
    worker: process.env.FRIDAY_WORKER_ID, generation: Number(process.env.FRIDAY_WORKER_GENERATION), op, ...fields,
  });
  if (!res?.ok) throw new CheckpointStop("Checkpoint rejected");
  const p = await res.json() as Saved;
  if (p.state !== "running" && p.state !== op) throw new CheckpointStop("Task paused");
  return p;
}

async function checkLayout(args: AgentLaunchArgs, startUrl: string, widths: number[], saved: Saved) {
  const session = new IsolatedBrowserSession();
  try {
    await session.launch();
    await session.navigate(startUrl);
    // A follow-up may arrive while this same worker is still measuring.
    while (true) {
      const result = await runLayout(widths, saved, async (width, revision) => {
        await checkpoint(args, "read");
        const sample = await session.measurePublicViewport(width);
        if (!sample.overflowPx) return sample;
        const image = await session.maskedViewport();
        const slot = await coordFetch(args, "POST", "/v1/artifacts", {
          task_id: args.taskId, revision: "viewport-" + revision,
          media_class: "SHARED", audience: "owner", mime_type: "image/jpeg",
          size_bytes: Buffer.byteLength(image, "base64"), ttl_seconds: 86400,
        });
        if (!slot?.ok) return sample;
        const {artifact_id} = await slot.json() as {artifact_id: string};
        const uploaded = await coordFetch(args, "POST", "/v1/artifacts/" + encodeURIComponent(artifact_id) + "/complete", {content_base64: image});
        return uploaded?.ok ? {...sample, artifact: artifact_id} : sample;
      }, async (sample, index) => {
        saved = await checkpoint(args, "measure", {action:"viewport", index, evidence:JSON.stringify(sample)});
      });
      saved = await checkpoint(args, "read");
      if (saved.repeat_width && widths.includes(saved.repeat_width)) continue;
      await checkpoint(args, result.partial ? "pause" : "succeeded", {
        action: result.partial ? "MISSING_SCREENSHOT" : "viewport", receipt: result.report, evidence: result.results.map(r => r.innerWidth + "/" + r.scrollWidth).join(", "),
      });
      return;
    }
  } finally { await session.close(); }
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
  await page.mouse.move(x, y);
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

  } catch {
    // Ignore transient frame detached errors
  }
}

export async function clickVisualCursor(page: Page, x: number, y: number): Promise<void> {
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

export async function collectInteractiveDom(page: Page): Promise<InteractiveDomNode[]> {
  try {
    return await page.evaluate((editable) => {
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
        // Field values can also appear in innerText (contenteditable),
        // accessible labels or parent buttons. Never serialize those labels.
        const rawLabel = el.closest(editable) || el.querySelector(editable) ? "field" :
          el.getAttribute("aria-label") ||
          el.getAttribute("placeholder") ||
          el.getAttribute("title") ||
          (el as HTMLElement).innerText ||
          el.getAttribute("name") ||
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
          cx: Math.round((cxPx / vw) * 1000),
          cy: Math.round((cyPx / vh) * 1000),
          px: cxPx,
          py: cyPx,
        });
        if (out.length >= 65) break;
      }
      return out;
    }, editableSelector);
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

// Only one explicit, read-only goal is eligible. Preserve compound goals for planning.
export function directRead(prompt: string, url: string): "title" | "heading" | null {
  const match = /^\s*(?:friday[, ]+)?(?:(?:get|read|show|check) (?:the )?(?:page )?(title|heading) (?:of |from )?(https?:\/\/\S+)|(https?:\/\/\S+) (?:ka |ki )?(title|heading)(?: dikhao| batao)?)\s*$/i.exec(prompt);
  if (!match || (match[2] || match[3]) !== url) return null;
  return (match[1] || match[4]).toLowerCase() === "title" ? "title" : "heading";
}

export async function enterText(page: Page, action: Pick<VisionBrowserStep, "clear_first" | "text" | "press_enter">) {
  await assertObservable(page);
  if (!await isEditableFocused(page)) throw Error("Editable focus lost");
  const target = await page.evaluateHandle(() => document.activeElement);
  try {
    if (action.clear_first) await page.keyboard.press("Control+a");
    if (!await page.evaluate(el => el === document.activeElement, target)) throw Error("Focus changed");
    if (action.text) {
      // Chromium emits a single input event for plain text. Keep key events for custom editors.
      const plain = await page.evaluate(el => el instanceof HTMLTextAreaElement ||
        (el instanceof HTMLInputElement && ["search","text","url","tel"].includes(el.type)), target);
      if (plain) await page.keyboard.insertText(action.text);
      else await page.keyboard.type(action.text, {delay: 0});
    } else if (action.clear_first) await page.keyboard.press("Backspace");
    if (action.press_enter) {
      await assertObservable(page);
      if (!await page.evaluate(el => el === document.activeElement, target)) throw Error("Focus changed");
      await page.keyboard.press("Enter");
    }
  } finally { await target.dispose(); }
}

// One in-flight preview per session. Slow consumers drop intermediate frames.
const uploading = new WeakSet<Page>();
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
    const b64 = await maskedFrame(page, quality);
    if (uploading.has(page)) return b64;
    uploading.add(page);
    void coordFetch(args, "POST", `/v1/tasks/${encodeURIComponent(args.taskId)}/takeover/frame`, {
      current_url: publicOrigin(page.url()),
      status_text: statusText,
      frame_jpeg_base64: b64,
      active_input: activeInput,
    }).finally(() => uploading.delete(page));
    return b64;
  } catch (err) {
    if (err instanceof PrivatePage) throw err;
    return "";
  }
}

async function applyRemoteInputs(
  args: AgentLaunchArgs,
  page: Page
): Promise<{ mode: "automated" | "paused" | "stopped"; applied: number }> {
  let takeoverMode: "automated" | "paused" | "stopped" = "automated";
  let applied = 0;
  const stRes = await coordFetch(args, "GET", `/v1/tasks/${encodeURIComponent(args.taskId)}/takeover?initial=1`);
  if (!stRes?.ok) throw new CheckpointStop("Takeover state unavailable");
  if (stRes && stRes.ok) {
    const st = (await stRes.json()) as { state?: string; snapshot_suspended?: boolean };
    if (st.snapshot_suspended && args.prompt.trim() !== "__interactive__") {
      return {mode:"paused", applied:-1};
    }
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
      } catch (err) {
        if (err instanceof PrivatePage) throw err;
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
  reserve: () => Promise<Saved>,
  signal?: AbortSignal
): Promise<VisionBrowserStep> {
  const domTable = domNodes
    .map((n) => `[${n.id}] <${n.tag} role=${n.role}> "${n.label}" @(${n.cx},${n.cy})`)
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
    '- {"thought":"...","action":"done","verification_evidence":"Exact verbatim visible text proving the goal","summary":"Honest outcome summary","status":"Completed"}\n' +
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
            text: `Goal: ${publicGoal(goal)}\nCurrent URL: ${currentUrl}\nStep: ${step}\nInteractive DOM Elements:\n${domTable || "(none)"}\nHistory:\n${history.slice(-8).join("\n") || "Start"}`,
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
    await reserve();
    const resp = await fetch(`https://generativelanguage.googleapis.com/v1beta/models/${m}:generateContent`, {
      method: "POST",
      headers: { "Content-Type": "application/json", "x-goog-api-key": k },
      body: JSON.stringify(payload),
      signal: signal ? AbortSignal.any([signal, AbortSignal.timeout(25000)]) : AbortSignal.timeout(25000),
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
  const startUrl = extractDirectUrlFromPrompt(args.prompt, args.url);

  let context: BrowserContext | null = null;
  let stopped = false;

  try {
    publicGoal(args.prompt);
    const saved = await checkpoint(args, "read");
    const widths = layoutWidths(args.prompt);
    if (widths.length && (args.url || /https?:\/\//i.test(args.prompt))) {
      await checkLayout(args, startUrl, widths, saved);
      return;
    }
    const read = directRead(args.prompt, startUrl);
    if (!apiKey && !read && args.prompt.trim() !== "__interactive__") {
      await checkpoint(args, "pause", {action:"NO_MODEL"});
      return;
    }
    const executablePath = brave ?? resolveChromiumExecutable();
    const profileDir = path.join("/tmp", `friday-live-browser-${args.taskId}`);
    mkdirSync(profileDir, { recursive: true, mode: 0o700 });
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
        origin_url: publicOrigin(startUrl),
      });
    }

    const page = context.pages()[0] ?? (await context.newPage());
    page.setDefaultTimeout(15_000);

    const target = assertAllowedDestination(startUrl);
    const response = await page.goto(target.toString(), { waitUntil: "domcontentloaded", timeout: 25_000 });
    await assertObservable(page);
    if (read) {
      if (!response?.ok() || new URL(page.url()).origin !== target.origin) throw Error("Unexpected destination");
      const observed = page.url();
      const value = (read === "title" ? await page.title() :
        await page.locator("h1:visible").first().innerText({timeout:2500})).trim().slice(0, 300);
      await assertObservable(page);
      if (!value || page.url() !== observed) throw Error("No stable result");
      await checkpoint(args, "succeeded", {receipt: value, evidence: read + " · " + target.origin + " · " + value});
      return;
    }
    await ensureVisualCursor(page);

    const vp = page.viewportSize() ?? { width: 1280, height: 760 };
    const history: string[] = saved.history ?? [];
    let lastPausedFrameAt = 0;

    let step = saved.cursor + 1;
    let heartbeat = Date.now();
    while (!stopped) {
      // Honor takeover pause / stop / remote inputs with real-time 70ms input pump
      while (!stopped) {
        if (Date.now() - heartbeat > 20000) {
          await checkpoint(args, "read");
          heartbeat = Date.now();
        }
        const { mode, applied } = await applyRemoteInputs(args, page);
        if (mode === "stopped") return;
        if (mode === "paused") {
          if (applied < 0) { await page.waitForTimeout(200); continue; }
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
        const observedUrl = page.url();
        const [b64, domNodes] = await Promise.all([
          pushFrame(args, page, `Step ${step}: Observing DOM & viewport...`),
          interactiveOnly ? Promise.resolve([]) : collectInteractiveDom(page),
        ]);
        if (interactiveOnly) {
          await page.waitForTimeout(220);
          continue;
        }
        let pending = false;
        try {
          if (!b64) throw new Error("No verified page frame");
          await assertObservable(page);
          if (page.url() !== observedUrl) continue;
          const aiAbort = new AbortController();
          let polling = false;
          const abortTimer = setInterval(() => {
            if (polling) return;
            polling = true;
            void coordFetch(args, "GET", `/v1/tasks/${encodeURIComponent(args.taskId)}/takeover`).then(async (res) => {
              if (!res?.ok) return;
              const st = (await res.json()) as { state?: string };
              if (st.state === "takeover_paused" || st.state === "stopped") {
                aiAbort.abort();
              }
            }).catch(() => aiAbort.abort()).finally(() => {polling = false;});
          }, 250);
          const modelStarted = performance.now();
          let action: VisionBrowserStep;
          try {
            action = await askGeminiBrowserVision(apiKey, visionModel, args.prompt, publicOrigin(page.url()), b64, domNodes, history, step, () => checkpoint(args, "think"), aiAbort.signal);
          } finally {
            clearInterval(abortTimer);
          }
          const modelMs = Math.round(performance.now() - modelStarted);
          await assertObservable(page);
          if (aiAbort.signal.aborted || page.url() !== observedUrl) continue;
          const desc = (action.status ?? action.action).slice(0, 140);
          if (!["click_element","type_element","click","move","type","scroll","key","goto","back","refresh","wait","done","error"].includes(action.action)) {
            throw new Error("Unrecognized browser action");
          }

          if (action.action === "done") {
            const ev = (action.verification_evidence ?? "").trim();
            if (!visibleEvidence(await page.evaluate(() => document.body?.innerText ?? ""), ev)) {
              history.push(`Step ${step} verification gate: provide explicit visual verification_evidence before finishing.`);
              break;
            }
            await pushFrame(args, page, action.summary ?? "Completed");
            await checkpoint(args, "succeeded", {receipt: (action.summary || ev).slice(0, 500), evidence: ev.slice(0, 512)});
            return;
          }
          if (action.action === "error") {
            await checkpoint(args, "failed", {receipt:(action.summary || "Browser vision error").slice(0, 220)});
            return;
          }
          if (action.action === "click_element" || action.action === "type_element") {
            const old = domNodes.find(n => n.id === action.id);
            const fresh = (await collectInteractiveDom(page)).find(n => n.id === action.id);
            if (!old || !fresh || JSON.stringify(old) !== JSON.stringify(fresh)) {
              history.push("Target changed, inspect again.");
              continue;
            }
          }
          const intent = {action: action.action, index: step};
          await checkpoint(args, "begin", intent);
          pending = true;
          const inputStarted = performance.now();
          await assertObservable(page);
          if (page.url() !== observedUrl) throw Error("Page changed");
          if (action.action === "goto" && action.url) {
            const dst = assertAllowedDestination(action.url);
            await page.goto(dst.toString(), { waitUntil: "domcontentloaded", timeout: 20_000 });
            await ensureVisualCursor(page);
            history.push(`Step ${step}: navigated to ${dst.origin} -> landed on ${publicOrigin(page.url())}`);
          } else if ((action.action === "click_element" || action.action === "type_element") && action.id !== undefined) {
            const node = domNodes.find((n) => n.id === action.id);
            if (!node) {
              history.push(`Step ${step}: DOM element [${action.id}] not found on current viewport; re-grounding.`);
            } else {
              const beforeUrl = publicOrigin(page.url());
              await clickVisualCursor(page, node.px, node.py);
              if (action.action === "type_element") {
                await enterText(page, action);
              }
              const afterUrl = publicOrigin(page.url());
              history.push(
                `Step ${step}: ${action.action} [${node.id} "${node.label}"] -> url=${afterUrl}${afterUrl !== beforeUrl ? " (navigated)" : ""}`
              );
            }
          } else if (action.action === "move" && action.x !== undefined && action.y !== undefined) {
            const px = normalizeGridToViewport(action.x, vp.width);
            const py = normalizeGridToViewport(action.y, vp.height);
            await moveVisualCursor(page, px, py, "HOVER");
            history.push(`Step ${step}: hovered (${action.x},${action.y}) - ${desc}`);
          } else if (action.action === "click" && action.x !== undefined && action.y !== undefined) {
            const px = normalizeGridToViewport(action.x, vp.width);
            const py = normalizeGridToViewport(action.y, vp.height);
            const beforeUrl = publicOrigin(page.url());
            await clickVisualCursor(page, px, py);
            history.push(`Step ${step}: clicked (${action.x},${action.y}) -> url=${publicOrigin(page.url())}${publicOrigin(page.url()) !== beforeUrl ? " (navigated)" : ""}`);
          } else if (action.action === "type") {
            if (action.x !== undefined && action.y !== undefined) {
              const px = normalizeGridToViewport(action.x, vp.width);
              const py = normalizeGridToViewport(action.y, vp.height);
              await clickVisualCursor(page, px, py);
            }
            await enterText(page, action);
            history.push(`Step ${step}: typed [hidden] -> url=${publicOrigin(page.url())}`);
          } else if (action.action === "key" && action.key) {
            await page.keyboard.press(action.key);
            history.push(`Step ${step}: pressed ${action.key}`);
          } else if (action.action === "scroll") {
            const scrollDelta = action.delta ?? 500;
            await moveVisualCursor(page, Math.round(vp.width * 0.5), Math.round(vp.height * 0.5), scrollDelta > 0 ? "SCROLL ↓" : "SCROLL ↑");
            await page.mouse.wheel(0, scrollDelta);
            history.push(`Step ${step}: scrolled ${scrollDelta}`);
          } else if (action.action === "back") {
            await page.goBack();
            history.push(`Step ${step}: back`);
          } else if (action.action === "refresh") {
            await page.reload({ waitUntil: "domcontentloaded", timeout: 20_000 });
            history.push(`Step ${step}: refreshed`);
          } else {
            await page.waitForTimeout(Math.min(5000, Math.max(800, (action.seconds ?? 1.5) * 1000)));
          }
          const actionMs = Math.round(performance.now() - inputStarted);
          const evidence = `${publicOrigin(page.url())} · model + reservation ${modelMs} ms · action ${actionMs} ms`;
          await checkpoint(args, "commit", {...intent, evidence});
          pending = false;
          step++;
          } catch (err) {
            if (pending || err instanceof CheckpointStop || err instanceof PrivatePage) throw err;
            if ((err as { name?: string })?.name === "AbortError") {
              history.push(`Step ${step}: yielded immediately to owner Take Over`);
              continue;
            }
            throw err;
          }
          break;
        }
    }

  } catch (err) {
    if (err instanceof CheckpointStop) return;
    try {
      await checkpoint(args, "pause", {action: err instanceof PrivatePage ? "PRIVATE_LOGIN" : "NEEDS_INPUT"});
    } catch (stop) { if (!(stop instanceof CheckpointStop)) throw stop; }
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
