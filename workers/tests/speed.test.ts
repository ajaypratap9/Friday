import assert from "node:assert/strict";
import test from "node:test";
import type {Page} from "playwright-core";
import {directRead, enterText} from "../jobs/live_browser_agent.ts";
import {PrivatePage} from "../web/observation.ts";

test("only complete read requests for the same URL skip planning", () => {
  const url="https://example.org/";
  assert.equal(directRead("Get title of "+url,url),"title");
  assert.equal(directRead(url+" ki heading dikhao",url),"heading");
  assert.equal(directRead("Get title of "+url+" and print it",url),null);
  assert.equal(directRead("Get title of "+url,"https://other.org/"),null);
});

function field(sensitive=false,focus=true) {
  const events:string[]=[];
  const page={
    frames:()=>[{url:()=>sensitive?"https://example.org/login":"https://example.org",
      evaluate:async()=>false}],
    evaluateHandle: async()=>({dispose:async()=>{}}),
    evaluate:async(fn:Function)=>fn.toString().includes("=== document.activeElement")?focus:true,
    keyboard:{press:async(k:string)=>events.push(k), insertText:async(s:string)=>events.push("input-"+s.length)},
  } as unknown as Page;
  return {events,page};
}
test("100 characters use one insertion, preserving explicit Enter",async()=>{
  const {events,page}=field();
  await enterText(page,{clear_first:true,text:"a".repeat(100),press_enter:true});
  assert.deepEqual(events,["Control+a","input-100","Enter"]);
});
test("login or lost focus prevents insertion",async()=>{
  const a=field(true), b=field(false,false);
  await assert.rejects(enterText(a.page,{text:"abc"}),PrivatePage);
  await assert.rejects(enterText(b.page,{text:"abc"}),/Focus/);
  assert.deepEqual(a.events,[]);
  assert.deepEqual(b.events,[]);
});
