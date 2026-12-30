import assert from "node:assert/strict";
import test from "node:test";
import { runInNewContext } from "node:vm";
import type { Page } from "playwright-core";

import { collectInteractiveDom } from "../jobs/live_browser_agent.ts";
import { assertObservable, maskedFrame, PrivatePage, publicGoal, publicOrigin } from "../web/observation.ts";

const secret = "CANARY_67pL";
function fixture(attrs: Record<string, string>, origin = "https://example.org/", nested = false) {
  const field = {
    tagName: "INPUT", type: attrs.type, value: secret, innerText: secret,
    getAttribute: (key: string) => attrs[key] ?? null,
    getBoundingClientRect: () => ({ width: 42, height: 20, left: 0, top: 0, bottom: 20, right: 42 }),
    closest: (selector: string) => selector.includes("input") ? field : null,
  };
  const scope = {
    document: { querySelectorAll: () => [field] },
    window: { innerWidth: 500, innerHeight: 500,
    getComputedStyle: () => ({ display: "block", visibility: "visible", opacity: "1" }) },
  };
  let shots = 0;
  const evaluate = async (fn: Function, arg: string) =>
    runInNewContext("(" + fn.toString() + ")(arg)", { ...scope, arg });
  const frame = { url: () => origin, evaluate };
  const page = {
    ...frame,
    frames: () => nested ? [{ url: () => "https://example.org", evaluate: async () => false }, frame] : [frame],
    locator: (selector: string) => selector,
    screenshot: async ({mask}: {mask: string[]}) => {
      shots++;
      assert.match(mask[0], /input/);
      assert.match(mask[0], /iframe/);
      return Buffer.from("masked");
    },
  } as unknown as Page;
  return {page, shots: () => shots};
}

test("private forms and nested logins never produce a screenshot", async () => {
  const fields: Record<string, string>[] = [{type:"password"}, {name:"otp"}, {autocomplete:"cc-number"},
    {autocomplete:"one-time-code"}, {id:"api_key"}, {type:"email"}];
  for (const attrs of fields) {
    const fake = fixture(attrs, undefined, true);
    await assert.rejects(maskedFrame(fake.page, 62), PrivatePage);
    assert.equal(fake.shots(), 0);
  }
  for (const url of ["https://example.org/login", "https://example.org/?token=CANARY"]) {
    await assert.rejects(assertObservable(fixture({},url).page), PrivatePage);
  }
});

test("no field values, editable labels or URL secrets enter observations", async () => {
  const {page} = fixture({type:"search","aria-label":secret});
  const nodes = await collectInteractiveDom(page);
  assert.equal(nodes.length, 1);
  assert.equal(nodes[0].label, "field");
  assert.equal(JSON.stringify(nodes).includes(secret), false);
  assert.equal(publicGoal("Open https://user:pass@example.org/reset/CANARY?token=CANARY"), "Open https://example.org");
  assert.equal(publicOrigin("https://user:pass@example.org/reset/CANARY?q=token#id"), "https://example.org");
  assert.equal(await maskedFrame(page, 62), Buffer.from("masked").toString("base64"));
});

test("failed frame inspection and navigation while capturing fail closed", async () => {
  const {page} = fixture({});
  const stale = { ...page, frames: () => [{url: page.url, evaluate: async () => {throw Error("detached");}}] };
  await assert.rejects(maskedFrame(stale as unknown as Page, 45), PrivatePage);
  let reads = 0;
  const changed = {...page, url: () => "https://example.org/" + reads++};
  await assert.rejects(maskedFrame(changed as Page, 45), PrivatePage);
});

test("explicit credentials in instructions never enter the model goal", () => {
  for (const prompt of ["password: CANARY", "OTP 123456", "api_key=CANARY", "password hai CANARY"]) {
    assert.throws(() => publicGoal(prompt), PrivatePage);
  }
  assert.equal(publicGoal("Open the password settings"), "Open the password settings");
});
