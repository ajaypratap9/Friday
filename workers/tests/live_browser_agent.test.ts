import assert from "node:assert/strict";
import test from "node:test";
import { extractSearchIntent, resolveBraveExecutable } from "../jobs/live_browser_agent.ts";

test("live_browser_agent extracts YouTube Marvel trailer intent cleanly", () => {
  const intent = extractSearchIntent(
    "Open Brave browser, search YouTube and play latest Marvel trailer manually with cursor and keyboard",
    ""
  );
  assert.equal(intent.mode, "youtube_search");
  assert.equal(intent.url, "https://www.youtube.com");
  assert.match(intent.query.toLowerCase(), /marvel|latest/);

  const explicit = extractSearchIntent("open https://example.com/docs", "https://example.com/docs");
  assert.equal(explicit.mode, "open_url");
  assert.equal(explicit.url, "https://example.com/docs");
});

test("resolveBraveExecutable checks standard Linux Brave path safely", () => {
  const pathOrNull = resolveBraveExecutable();
  assert.ok(pathOrNull === null || pathOrNull.length > 0);
});
