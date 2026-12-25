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
  action: "goto" | "click" | "type" | "key" | "scroll" | "back" | "wait" | "done" | "error";
  url?: string;
  x?: number;
  y?: number;
  text?: string;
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
  return "https://www.google.com";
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

async function pushFrame(args: AgentLaunchArgs, page: Page, statusText: string): Promise<string> {
  try {
    const shot = await page.screenshot({ type: "jpeg", quality: 60, fullPage: false });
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
            await page.mouse.move(x, y, { steps: 10 });
            await page.mouse.click(x, y);
            break;
          }
          case "type":
            if (ev.text_value) {
              const sendEnter = ev.text_value.endsWith("\n");
              const clean = ev.text_value.replace(/\n+$/, "");
              if (clean) await page.keyboard.type(clean, { delay: 25 });
              if (sendEnter) await page.keyboard.press("Enter");
            }
            break;
          case "scroll":
            await page.mouse.wheel(0, Math.round((ev.y_norm || 0.4) * 600));
            break;
          case "navigate":
            if (ev.url_value) {
              const target = assertAllowedDestination(ev.url_value);
              await page.goto(target.toString(), { waitUntil: "domcontentloaded" });
            }
            break;
          case "back":
            await page.goBack();
            break;
          case "key":
            if (ev.text_value) await page.keyboard.press(ev.text_value);
            break;
        }
      } catch {
        // Ignore transient input errors during page load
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
    "You are FRIDAY Browser Vision Agent inside an isolated browser viewport (1280x760), working like Muse AI.\n" +
    "Inspect the live screenshot carefully and return ONLY ONE raw JSON action.\n" +
    "Coordinates x and y use normalized 0..1000 scale across the viewport.\n" +
    "Actions:\n" +
    '- {"thought":"...","action":"goto","url":"https://...","status":"Navigating..."}\n' +
    '- {"thought":"...","action":"click","x":500,"y":300,"status":"Clicking..."}\n' +
    '- {"thought":"...","action":"type","x":500,"y":300,"text":"...","press_enter":true,"status":"Typing..."}\n' +
    '- {"thought":"...","action":"key","key":"Enter|Escape|Tab|Backspace|ArrowDown","status":"..."}\n' +
    '- {"thought":"...","action":"scroll","delta":500,"status":"Scrolling..."}\n' +
    '- {"thought":"...","action":"back","status":"Going back..."}\n' +
    '- {"thought":"...","action":"wait","seconds":2,"status":"Waiting..."}\n' +
    '- {"thought":"...","action":"done","summary":"Exact answer or verified state seen on screen","status":"Completed"}\n' +
    "Never hardcode or guess links. Use what you visually see on screen or navigate cleanly to any legitimate site needed for the goal.";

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

    const page = context.pages()[0] ?? (await context.newPage());
    page.setDefaultTimeout(15_000);
    await page.goto(assertAllowedDestination(startUrl).toString(), { waitUntil: "domcontentloaded", timeout: 25_000 });
    await page.waitForTimeout(1200);

    const vp = page.viewportSize() ?? { width: 1280, height: 760 };
    const history: string[] = [];

    for (let step = 1; step <= 18 && !stopped; step++) {
      // Honor takeover pause / stop / remote inputs
      while (!stopped) {
        const mode = await applyRemoteInputs(args, page);
        if (mode === "stopped") {
          await updateStatus(args, "cancelled", "Stopped by owner");
          return;
        }
        const b64 = await pushFrame(args, page, mode === "paused" ? "Takeover active (your control)" : `Step ${step}: Observing page...`);
        if (mode !== "paused") {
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
              history.push(`Step ${step}: navigated to ${dst.toString()}`);
              await page.waitForTimeout(1500);
            } else if (action.action === "click" && action.x !== undefined && action.y !== undefined) {
              const px = normalizeGridToViewport(action.x, vp.width);
              const py = normalizeGridToViewport(action.y, vp.height);
              await page.mouse.move(px, py, { steps: 14 });
              await page.mouse.click(px, py);
              history.push(`Step ${step}: clicked (${action.x},${action.y}) - ${desc}`);
              await page.waitForTimeout(1400);
            } else if (action.action === "type") {
              if (action.x !== undefined && action.y !== undefined) {
                const px = normalizeGridToViewport(action.x, vp.width);
                const py = normalizeGridToViewport(action.y, vp.height);
                await page.mouse.move(px, py, { steps: 12 });
                await page.mouse.click(px, py);
              }
              if (action.text) {
                await page.keyboard.type(action.text, { delay: 35 });
              }
              if (action.press_enter) {
                await page.keyboard.press("Enter");
              }
              history.push(`Step ${step}: typed "${action.text ?? ""}"`);
              await page.waitForTimeout(1800);
            } else if (action.action === "key" && action.key) {
              await page.keyboard.press(action.key);
              history.push(`Step ${step}: pressed ${action.key}`);
              await page.waitForTimeout(1000);
            } else if (action.action === "scroll") {
              await page.mouse.wheel(0, action.delta ?? 480);
              history.push(`Step ${step}: scrolled`);
              await page.waitForTimeout(900);
            } else if (action.action === "back") {
              await page.goBack();
              history.push(`Step ${step}: back`);
              await page.waitForTimeout(1200);
            } else {
              await page.waitForTimeout(Math.min(5000, Math.max(800, (action.seconds ?? 1.5) * 1000)));
            }
          } catch (err) {
            history.push(`Step ${step} retry: ${err instanceof Error ? err.message : String(err)}`);
            await page.waitForTimeout(1200);
          }
          break;
        }
        await page.waitForTimeout(650);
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
