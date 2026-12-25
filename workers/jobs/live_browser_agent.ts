import { existsSync, mkdirSync, writeFileSync } from "node:fs";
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

export interface SearchIntent {
  mode: "youtube_search" | "open_url" | "web_search";
  url: string;
  query: string;
}

export function resolveBraveExecutable(): string | null {
  const candidates = [
    process.env.FRIDAY_BRAVE_PATH,
    "/usr/bin/brave-browser",
    "/usr/bin/brave",
    "/usr/bin/google-chrome",
  ].filter((v): v is string => Boolean(v && v.trim()));
  for (const c of candidates) {
    if (existsSync(c)) {
      return c;
    }
  }
  return null;
}

export function extractSearchIntent(prompt: string, rawUrl: string): SearchIntent {
  const trimmedUrl = rawUrl.trim();
  const lower = prompt.toLowerCase();
  if (lower.includes("youtube") || lower.includes("trailer") || lower.includes("video")) {
    let query = prompt
      .replace(/https?:\/\/\S+/gi, " ")
      .replace(/\b(open|launch|brave|browser|chrome|my laptop|desktop|on laptop|with cursor|keyboard|cursor|and|manually|search|youtube|on|pe|par|me|play|watch|kholo|chalao|karo|test|ise|screen ka access do)\b/gi, " ")
      .replace(/^[,.\s]+|[,.\s]+$/g, "")
      .replace(/\s+/g, " ")
      .trim();
    if (!query || query.length < 3) {
      query = lower.includes("marvel") ? "latest Marvel trailer" : "trending tech";
    }
    return { mode: "youtube_search", url: "https://www.youtube.com", query };
  }
  if (trimmedUrl) {
    return { mode: "open_url", url: trimmedUrl, query: "" };
  }
  const cleanQuery = prompt
    .replace(/\b(open|search|google|browser|brave|website|browse|for|check|visit)\b/gi, " ")
    .replace(/\s+/g, " ")
    .trim() || prompt.trim();
  return {
    mode: "web_search",
    url: `https://duckduckgo.com/?q=${encodeURIComponent(cleanQuery)}`,
    query: cleanQuery,
  };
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

async function pushFrame(args: AgentLaunchArgs, page: Page, statusText: string): Promise<void> {
  try {
    const shot = await page.screenshot({ type: "jpeg", quality: 58, fullPage: false });
    await coordFetch(args, "POST", `/v1/tasks/${encodeURIComponent(args.taskId)}/takeover/frame`, {
      current_url: page.url(),
      status_text: statusText,
      frame_jpeg_base64: shot.toString("base64"),
    });
  } catch {
    // Page might be navigating or closing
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
            await page.mouse.move(x, y, { steps: 6 });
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
            await page.mouse.wheel(0, Math.round((ev.y_norm || 0.3) * 600));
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
        // Ignore transient input errors during navigation
      }
    }
  }
  return takeoverMode;
}

async function moveAndClickLocator(page: Page, selector: string): Promise<boolean> {
  const loc = page.locator(selector).first();
  try {
    await loc.waitFor({ state: "visible", timeout: 8_000 });
    const box = await loc.boundingBox();
    if (!box) return false;
    const cx = box.x + box.width / 2;
    const cy = box.y + box.height / 2;
    await page.mouse.move(cx, cy, { steps: 14 });
    await page.mouse.click(cx, cy);
    return true;
  } catch {
    return false;
  }
}

export async function runLiveBrowserAgent(args: AgentLaunchArgs): Promise<void> {
  const useVisibleBrave = args.useBrave && Boolean(process.env.DISPLAY || process.env.WAYLAND_DISPLAY);
  const bravePath = useVisibleBrave ? resolveBraveExecutable() : null;
  const executablePath = bravePath ?? resolveChromiumExecutable();
  const intent = extractSearchIntent(args.prompt, args.url);

  const profileDir = path.join("/tmp", `friday-live-browser-${args.taskId}`);
  mkdirSync(profileDir, { recursive: true });

  await updateStatus(args, "running", bravePath ? `Opening Brave -> ${intent.url}` : `Opening headless browser -> ${intent.url}`);

  let context: BrowserContext | null = null;
  let stopped = false;
  let statusText = "Launching browser...";

  try {
    const launchArgs = [
      "--no-first-run",
      "--no-default-browser-check",
      "--disable-background-networking",
      "--no-sandbox",
      "--autoplay-policy=no-user-gesture-required",
    ];
    if (useVisibleBrave) {
      launchArgs.push("--start-maximized");
    }

    context = await chromium.launchPersistentContext(profileDir, {
      executablePath,
      headless: !useVisibleBrave,
      viewport: { width: 1280, height: 760 },
      args: launchArgs,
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

    // Background stream + Admin takeover relay loop
    const streamer = (async () => {
      while (!stopped) {
        const mode = await applyRemoteInputs(args, page);
        if (mode === "stopped") {
          stopped = true;
          break;
        }
        await pushFrame(args, page, mode === "paused" ? "Takeover active (human control)" : statusText);
        await new Promise((r) => setTimeout(r, 700));
      }
    })();

    const waitWhilePaused = async () => {
      while (!stopped) {
        const stRes = await coordFetch(args, "GET", `/v1/tasks/${encodeURIComponent(args.taskId)}/takeover`);
        if (stRes && stRes.ok) {
          const st = (await stRes.json()) as { state?: string };
          if (st.state === "stopped") {
            stopped = true;
            throw new Error("STOPPED_BY_OWNER");
          }
          if (st.state === "takeover_paused") {
            await new Promise((r) => setTimeout(r, 500));
            continue;
          }
        }
        break;
      }
    };

    statusText = `Navigating to ${intent.url}`;
    await page.goto(assertAllowedDestination(intent.url).toString(), { waitUntil: "domcontentloaded", timeout: 25_000 });
    await page.waitForTimeout(1500);
    await waitWhilePaused();

    if (intent.mode === "youtube_search") {
      statusText = `Typing YouTube search: "${intent.query}"`;
      // Dismiss EU/India consent popup if present without touching unrelated buttons
      await page.locator('button[aria-label*="Accept"], button[aria-label*="Agree"]').first().click({ timeout: 2000 }).catch(() => {});

      const clickedSearch =
        (await moveAndClickLocator(page, 'input[name="search_query"]')) ||
        (await moveAndClickLocator(page, 'input#search')) ||
        (await moveAndClickLocator(page, 'yt-searchbox input'));
      if (clickedSearch) {
        await page.keyboard.type(intent.query, { delay: 45 });
        await page.keyboard.press("Enter");
      } else {
        await page.goto(`https://www.youtube.com/results?search_query=${encodeURIComponent(intent.query)}`, { waitUntil: "domcontentloaded" });
      }
      statusText = `Waiting for YouTube results for "${intent.query}"`;
      await page.waitForTimeout(2800);
      await waitWhilePaused();

      const clickedVideo =
        (await moveAndClickLocator(page, 'ytd-video-renderer a#video-title')) ||
        (await moveAndClickLocator(page, 'a#video-title'));
      if (clickedVideo) {
        statusText = `Playing selected YouTube video for "${intent.query}"`;
        await page.waitForTimeout(3500);
        // Ensure HTML5 player is playing if paused by autoplay policy
        await page.evaluate(() => {
          const vid = document.querySelector("video") as HTMLVideoElement | null;
          if (vid && vid.paused) {
            vid.muted = false;
            void vid.play().catch(() => {});
          }
        }).catch(() => {});
      }
      if (useVisibleBrave) {
        try {
          const proof = await page.screenshot({ type: "png", fullPage: false });
          writeFileSync("/tmp/friday-brave-youtube-proof.png", proof);
        } catch {
          // ignore debug artifact write failure
        }
      }
      // Keep live preview active briefly so Admin can inspect & tap Take Over cleanly on phone
      const dwellMs = useVisibleBrave ? 18_000 : 10_000;
      const deadline = Date.now() + dwellMs;
      while (!stopped && Date.now() < deadline) {
        await new Promise((r) => setTimeout(r, 800));
      }
    } else {
      statusText = `Loaded ${page.url()}`;
      await page.waitForTimeout(2500);
      const deadline = Date.now() + 8_000;
      while (!stopped && Date.now() < deadline) {
        await new Promise((r) => setTimeout(r, 800));
      }
    }

    if (!stopped) {
      await pushFrame(args, page, "Completed");
      await updateStatus(args, "succeeded", `${intent.mode} finished cleanly (${page.url()})`);
    }
    stopped = true;
    await streamer;
  } catch (err) {
    stopped = true;
    const msg = err instanceof Error ? err.message : String(err);
    await updateStatus(args, msg === "STOPPED_BY_OWNER" ? "cancelled" : "failed", msg.slice(0, 220));
  } finally {
    await context?.close().catch(() => {});
  }
}

function parseCliFlag(argv: string[], name: string): string {
  const idx = argv.indexOf(name);
  if (idx >= 0 && idx + 1 < argv.length) {
    return argv[idx + 1] ?? "";
  }
  return "";
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const argv = process.argv.slice(2);
  const taskId = parseCliFlag(argv, "--task-id");
  const coordUrl = parseCliFlag(argv, "--coord-url") || "http://127.0.0.1:18080";
  const operation = parseCliFlag(argv, "--operation") || "browser.agent";
  const prompt = parseCliFlag(argv, "--prompt");
  const url = parseCliFlag(argv, "--url");
  const token = process.env.FRIDAY_WORKER_TOKEN ?? "";
  const useBrave = process.env.FRIDAY_USE_BRAVE === "1" || operation === "desktop.brave_youtube";

  if (!taskId || !token) {
    console.error("Usage: live_browser_agent.ts --coord-url <url> --task-id <id> --prompt <text> (FRIDAY_WORKER_TOKEN required)");
    process.exit(2);
  }
  void runLiveBrowserAgent({ coordUrl, taskId, operation, prompt, url, useBrave, token });
}
