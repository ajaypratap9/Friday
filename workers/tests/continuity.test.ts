import assert from "node:assert/strict";
import test from "node:test";
import {layoutWidths, runLayout, visibleEvidence, type Measurement} from "../web/continuity.ts";

const prompt = "Friday, BeUnwrapd ka homepage 360, 390 aur 1440 pixels par check karo. Overflow mile toh screenshot aur cause dikhao. Deploy mat karna.";
const widths = layoutWidths(prompt);

test("layout intent and completion proof", () => {
  assert.deepEqual(widths,[360,390,1440]);
  assert.deepEqual(layoutWidths("click order 390 on https://example.org/360"),[]);
  assert.deepEqual(layoutWidths("fix and publish layout at 390px"),[]);
  assert.equal(visibleEvidence("Page loaded", "Page loaded"),false);
  assert.equal(visibleEvidence("Search results", "Completed"),false);
  assert.equal(visibleEvidence("Document\n  saved", "Document saved"),true);
});

function sample(width: number, overflow: number): Measurement {
  return { widthPx:width, heightPx:800, fontsReadyStatus:"loaded", innerWidth:width,
    overflowPx:overflow, scrollWidth:width+overflow, offender:overflow ? "div" : undefined };
}

for (const broken of [false,true]) {
  test("resume 360/390/1440 with one revised 390, overflow=" + broken,async () => {
    const history: string[] = [];
    const measured: number[] = [];
    async function measure(width:number,n:number) {
      measured.push(width);
      const overflow = broken && width===390 ? n : 0;
      return {...sample(width,overflow), artifact:overflow ? "ART-" + n : undefined};
    }
    async function save(m:Measurement,n:number) {
      history.push(n + ". viewport " + JSON.stringify(m));
      if (n===2) throw Error("restart");
    }
    await assert.rejects(runLayout(widths,{cursor:0,state:"running"},measure,save),/restart/);
    const res = await runLayout(widths,{cursor:2,state:"running",history,repeat_width:390},measure,save);
    assert.deepEqual(measured,[360,390,390,1440]);
    assert.equal(res.results.length,3);
    assert.equal(res.partial,false);
    assert.equal(res.results[1].overflowPx,broken ? 3 : 0);
    assert.equal(res.report.includes("ART-3"),broken);
    assert.ok(!res.report.includes("ART-2"));
  });
}
test("missing screenshot stays partial and wrong width cannot pass",async()=>{
  const saved={cursor:0,state:"running"};
  const res=await runLayout([360],saved,async w=>sample(w,15),async()=>{});
  assert.ok(res.partial);
  await assert.rejects(runLayout([360],saved,async()=>sample(359,0),async()=>{}));
});

import { IsolatedBrowserSession } from "../web/controller.ts";
import { runLiveBrowserAgent } from "../jobs/live_browser_agent.ts";

test("live layout path reopens from saved samples and uploads masked evidence without an inference", async t => {
  const measured: number[] = [];
  const history: string[] = [];
  const ops: string[] = [];
  let report = "";
  let repeat = 0;
  const session = IsolatedBrowserSession.prototype;
  t.mock.method(session, "launch", async () => {});
  t.mock.method(session, "navigate", async () => {});
  t.mock.method(session, "measurePublicViewport", async (width: number) => {
    measured.push(width);
    return sample(width, width === 390 ? 10 : 0);
  });
  t.mock.method(session, "maskedViewport", async () => "bWFza2Vk");
  t.mock.method(globalThis, "fetch", async (url:string, init:RequestInit) => {
    const body = JSON.parse(String(init.body));
    if (url.endsWith("/artifacts")) return Response.json({artifact_id:"ART-" + measured.length});
    if (url.endsWith("/complete")) {
      assert.equal(body.content_base64, "bWFza2Vk");
      return Response.json({});
    }
    assert.ok(url.endsWith("/checkpoint"));
    ops.push(body.op);
    if (body.op === "measure") {
      history.push(body.index + ". viewport " + body.evidence);
      if (history.length === 2) return new Response(null, {status:503});
      repeat = 0;
    }
    if (body.op === "succeeded") report = body.receipt;
    return Response.json({cursor:history.length, history, repeat_width:repeat, state: report ? "succeeded" : "running"});
  });
  const args = {taskId:"fixture",coordUrl:"https://coordinator.example",operation:"browser.vision_agent",
    url:"https://www.beunwrapd.in/",token:"mock",useBrave:false,prompt};
  await runLiveBrowserAgent(args);
  assert.equal(report,"");
  repeat = 390;
  await runLiveBrowserAgent(args);
  assert.deepEqual(measured,[360,390,390,1440]);
  assert.equal(ops.filter(x=>x==="succeeded").length,1);
  assert.ok(!ops.includes("think"));
  assert.match(report,/ART-3/);
  assert.doesNotMatch(report,/ART-2/);
});
