import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import test from "node:test";
import { extractDirectUrlFromPrompt, normalizeGridToViewport } from "../jobs/live_browser_agent.ts";

test("vision browser helpers map normalized coordinates and direct URLs without hardcoding", () => {
  assert.equal(normalizeGridToViewport(0, 1280), 2);
  assert.equal(normalizeGridToViewport(500, 1280), 640);
  assert.equal(normalizeGridToViewport(1000, 760), 758);
  assert.equal(extractDirectUrlFromPrompt("open https://github.com/ajaypratap9/Friday", ""), "https://github.com/ajaypratap9/Friday");
  assert.equal(extractDirectUrlFromPrompt("search top open source AI frameworks", ""), "https://duckduckgo.com");
});

test("vision_desktop_agent.py parses cleanly in Python", () => {
  execFileSync("python3", ["-m", "py_compile", "jobs/vision_desktop_agent.py"], { stdio: "pipe" });
});
