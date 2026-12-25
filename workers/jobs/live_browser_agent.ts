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

export interface VisionBrowserStep {
  thought?: string;
  action: "goto" | "move" | "click" | "type" | "key" | "scroll" | "back" | "refresh" | "wait" | "done" | "error";
  url?: string;
  x?: number;
  y?: number;
  text?: string;
  clear_first?: boolean;
  press_enter?: boolean;
  key?: string;
  delta?: number;
  seconds?: number;
  summary?: string;
  status?: string;
}

export function normalizeGridToViewport(coord: number, dimension: number): number {
  const clamped = Math.max(0, Math.min(1000, coord));
  return Math.max(2, Math.min(dimension - 2, Math.round((clamped / 1000) * dimension)));
}

export function extractDirectUrlFromPrompt(prompt: string, explicitUrl: string): string {
  if (explicitUrl && /^https?:\/\//i.test(explicitUrl.trim())) {
    return explicitUrl.trim();
  }
  const m = /https?:\/\/[^\s<>"']+/i.exec(prompt);
  if (m?.[0]) return m[0];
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

async function pushFrame(args: AgentLaunchArgs, page: Page, statusText: string): Promise<string> {
  try {
    await ensureVisualCursor(page);
    const shot = await page.screenshot({ type: "jpeg", quality: 68, fullPage: false });
    const b64 = shot.toString("base64");
    await coordFetch(args, "POST", `/v1/tasks/${encodeURIComponent(args.taskId)}/takeover/frame`, {
      current_url: page.url(),
      status_text: statusText,
      frame_jpeg_base64: b64,
    });
    return b64;
  } catch {
    return "";
  }
}

async function applyRemoteInputs(args: AgentLaunchArgs, page: Page): Promise<"automated" | "paused" | "stopped"> {
  let takeoverMode: "automated" | "paused" | "stopped" = "automated";
  const stRes = await coordFetch(args, "GET", `/v1/tasks/${encodeURIComponent(args.taskId)}/takeover`);
  if (stRes && stRes.ok) {
    const st = (await stRes.json()) as { state?: string };
    if (st.state === "stopped") return "stopped";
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
      try {
        switch (ev.kind) {
          case "tap": {
            const x = Math.max(2, Math.min(vp.width - 2, Math.round(ev.x_norm * vp.width)));
            const y = Math.max(2, Math.min(vp.height - 2, Math.round(ev.y_norm * vp.height)));
            await clickVisualCursor(page, x, y);
            break;
          }
          case "type":
            if (ev.text_value) {
              const sendEnter = ev.text_value.endsWith("\n");
              const clean = ev.text_value.replace(/\n+$/, "");
              if (clean) await page.keyboard.type(clean, { delay: 22 });
              if (sendEnter) await page.keyboard.press("Enter");
            }
            break;
          case "scroll":
            await page.mouse.wheel(0, Math.round((ev.y_norm || 0.45) * 620));
            break;
          case "scroll_up":
            await page.mouse.wheel(0, -Math.round(Math.abs(ev.y_norm || 0.45) * 620));
            break;
          case "navigate":
            if (ev.url_value) {
              const target = assertAllowedDestination(ev.url_value);
              await page.goto(target.toString(), { waitUntil: "domcontentloaded", timeout: 25_000 });
            }
            break;
          case "back":
            await page.goBack();
            break;
          case "refresh":
            await page.reload({ waitUntil: "domcontentloaded", timeout: 25_000 });
            break;
          case "key":
            if (ev.text_value === "F5" || ev.text_value === "Refresh") {
              await page.reload({ waitUntil: "domcontentloaded", timeout: 25_000 });
            } else if (ev.text_value) {
              await page.keyboard.press(ev.text_value);
            }
            break;
        }
      } catch {
        // Ignore transient input errors during page navigation
      }
    }
  }
  return takeoverMode;
}

async function askGeminiBrowserVision(
  apiKey: string,
  model: string,
  goal: string,
  currentUrl: string,
  jpegBase64: string,
  history: string[],
  step: number
): Promise<VisionBrowserStep> {
  const sysPrompt =
    "You are FRIDAY Browser Vision Agent inside a Chromium browser viewport (1280x760), operating with a visible animated cursor just like Muse AI.\n" +
    "Inspect the live screenshot carefully and return ONLY ONE raw JSON object (no markdown fences).\n" +
    "Coordinates x and y use normalized 0..1000 scale across the viewport.\n" +
    "Actions:\n" +
    '- {"thought":"...","action":"move","x":500,"y":300,"status":"Hovering menu..."} (glide cursor visibly to hover/reveal)\n' +
    '- {"thought":"...","action":"click","x":500,"y":300,"status":"Clicking result..."} (glide cursor and click any button, link, input, tab, consent banner)\n' +
    '- {"thought":"...","action":"type","x":500,"y":300,"text":"...","clear_first":true,"press_enter":true,"status":"Typing query..."} (clicks box if x,y given, clears if needed, types text cleanly)\n' +
    '- {"thought":"...","action":"scroll","delta":520,"status":"Scrolling down..."} (positive scrolls down, negative scrolls up)\n' +
    '- {"thought":"...","action":"key","key":"Enter|Escape|Tab|Backspace|ArrowDown|ArrowUp","status":"..."}\n' +
    '- {"thought":"...","action":"goto","url":"https://...","status":"Opening site..."} (ONLY use goto to jump to a domain when not already on a page with search/links)\n' +
    '- {"thought":"...","action":"back","status":"Going back..."} | {"action":"refresh","status":"Reloading..."}\n' +
    '- {"thought":"...","action":"wait","seconds":2,"status":"Waiting..."}\n' +
    '- {"thought":"...","action":"done","summary":"Exact answer or verified state seen on screen","status":"Completed"}\n' +
    "Rules like Muse AI:\n" +
    "- Control pages via cursor clicks, typing into search bars, clicking real search results, and scrolling — DO NOT shortcut a human task by pasting raw search-query URLs when you can visually click & type on the page!\n" +
    "- Dismiss cookie popups or consent banners visually when blocking the page.\n" +
    "- Wait until the requested result is visibly loaded on screen before returning done.";

  const payload = {
    systemInstruction: { parts: [{ text: sysPrompt }] },
    contents: [
      {
        role: "user",
        parts: [
          {
            text: `Goal: ${goal}\nCurrent URL: ${currentUrl}\nStep: ${step}/18\nHistory:\n${history.slice(-8).join("\n") || "Start"}`,
          },
          { inline_data: { mime_type: "image/jpeg", data: jpegBase64 } },
        ],
      },
    ],
    generationConfig: { temperature: 0.1, responseMimeType: "application/json" },
  };

  const resp = await fetch(`https://generativelanguage.googleapis.com/v1beta/models/${model}:generateContent`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "x-goog-api-key": apiKey },
    body: JSON.stringify(payload),
  });
  if (!resp.ok) {
    throw new Error(`Vision API HTTP ${resp.status}`);
  }
  const d = (await resp.json()) as {
    candidates?: Array<{ content?: { parts?: Array<{ text?: string }> } }>;
  };
  let raw = d.candidates?.[0]?.content?.parts?.[0]?.text?.trim() ?? "{}";
  raw = raw.replace(/^```(?:json)?\s*|\s*```$/g, "").trim();
  return JSON.parse(raw) as VisionBrowserStep;
}

export async function runLiveBrowserAgent(args: AgentLaunchArgs): Promise<void> {
  const apiKey = (process.env.GEMINI_CHAT_KEY ?? process.env.GEMINI_PLAN_KEY ?? "").trim();
  const visionModel = (process.env.FRIDAY_VISION_MODEL ?? "gemini-3-flash-preview").trim();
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
    await page.waitForTimeout(900);
    await ensureVisualCursor(page);

    const vp = page.viewportSize() ?? { width: 1280, height: 760 };
    const history: string[] = [];

    for (let step = 1; step <= 22 && !stopped; step++) {
      // Honor takeover pause / stop / remote inputs
      while (!stopped) {
        const mode = await applyRemoteInputs(args, page);
        if (mode === "stopped") {
          await updateStatus(args, "cancelled", "Stopped by owner");
          return;
        }
        const b64 = await pushFrame(
          args,
          page,
          mode === "paused" ? "Your Control (Tap, Zoom, Type, Scroll)" : `Step ${step}: Inspecting viewport...`
        );
        if (mode !== "paused") {
          if (interactiveOnly) {
            await page.waitForTimeout(350);
            continue;
          }
          if (!apiKey) {
            await page.waitForTimeout(4000);
            await updateStatus(args, "succeeded", `Loaded ${page.url()}`);
            return;
          }
          try {
            const action = await askGeminiBrowserVision(apiKey, visionModel, args.prompt, page.url(), b64, history, step);
            const desc = (action.status ?? action.thought ?? action.action).slice(0, 140);
            await pushFrame(args, page, desc);

            if (action.action === "done") {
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
              history.push(`Step ${step}: navigated to ${dst.toString()}`);
              await page.waitForTimeout(1300);
            } else if (action.action === "move" && action.x !== undefined && action.y !== undefined) {
              const px = normalizeGridToViewport(action.x, vp.width);
              const py = normalizeGridToViewport(action.y, vp.height);
              await moveVisualCursor(page, px, py, "HOVER");
              await pushFrame(args, page, desc);
              history.push(`Step ${step}: hovered (${action.x},${action.y}) - ${desc}`);
              await page.waitForTimeout(650);
            } else if (action.action === "click" && action.x !== undefined && action.y !== undefined) {
              const px = normalizeGridToViewport(action.x, vp.width);
              const py = normalizeGridToViewport(action.y, vp.height);
              await clickVisualCursor(page, px, py);
              await pushFrame(args, page, desc);
              history.push(`Step ${step}: clicked (${action.x},${action.y}) - ${desc}`);
              await page.waitForTimeout(1200);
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
                await page.keyboard.type(action.text, { delay: 32 });
              }
              if (action.press_enter) {
                await page.keyboard.press("Enter");
              }
              await pushFrame(args, page, desc);
              history.push(`Step ${step}: typed "${action.text ?? ""}"`);
              await page.waitForTimeout(1500);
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
              await page.waitForTimeout(1100);
            } else if (action.action === "refresh") {
              await page.reload({ waitUntil: "domcontentloaded", timeout: 20_000 });
              history.push(`Step ${step}: refreshed`);
              await page.waitForTimeout(1100);
            } else {
              await page.waitForTimeout(Math.min(5000, Math.max(800, (action.seconds ?? 1.5) * 1000)));
            }
          } catch (err) {
            history.push(`Step ${step} retry: ${err instanceof Error ? err.message : String(err)}`);
            await page.waitForTimeout(1000);
          }
          break;
        }
        await page.waitForTimeout(240);
      }
    }

    await pushFrame(args, page, "Finished");
    await updateStatus(args, "succeeded", `Browser vision finished at ${page.url()}`);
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
