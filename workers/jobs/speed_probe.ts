// Visible offline benchmark using the same cursor and text entry code as the live cloud worker.
import { chromium } from "playwright-core";
import { resolveChromiumExecutable } from "../web/controller.ts";
import { clickVisualCursor, enterText } from "./live_browser_agent.ts";

const start = performance.now();
const browser = await chromium.launch({ executablePath: resolveChromiumExecutable(), headless: false });
try {
  const page = await browser.newPage({viewport:{width:940,height:620}});
  await page.route("**/*", route => route.abort());
  await page.setContent(`<!doctype html><html lang="en"><title>FRIDAY • Local speed test</title>
  <style>
  * {box-sizing:border-box} body {background:#0a101c;color:#edf4ff;font:18px system-ui;margin:68px}
  small {font:600 13px monospace;letter-spacing:.14em;color:#66e0c3} h1{font-size:38px;margin:24px 0 10px}
  p {color:#b5c1d4} input,button{font:17px system-ui;border:0;border-radius:8px;padding:18px}
  input{display:block;width:100%;margin:32px 0 20px;background:#152337;color:#fff;outline-color:#72dfc7}
  button{background:#70e1cd;cursor:pointer;font-weight:700} progress{width:100%;accent-color:#70e1cd}
  output{display:block;margin:28px 0 12px}
  </style>
  <small>FRIDAY &nbsp; / &nbsp; LOCAL CHROMIUM</small>
  <h1>Pointer and typing test</h1><p>30 rounds on this page. No data leaves this test.</p>
  <input type=text aria-label="Sample text" autocomplete=off><button>Check sample</button>
  <output>Preparing…</output><progress max=30 value=0></progress>
  <script>
  const field=document.querySelector('input'), out=document.querySelector('output'), meter=document.querySelector('progress');
  document.querySelector('button').onclick=()=>{
    if (field.value === String(meter.value+1)+' '+ 'friday '.repeat(14)) {
      meter.value++; out.textContent=meter.value+' / 30 verified';
    }
  };
  </script></html>`);
  const startup = performance.now() - start;
  const field = await page.locator("input").boundingBox();
  const button = await page.locator("button").boundingBox();
  if (!field || !button) throw Error("Test page unavailable");
  const samples: number[] = [];
  for (let i=1; i<=30; i++) {
    const before = performance.now();
    await clickVisualCursor(page,field.x+40,field.y+26);
    await enterText(page,{clear_first:true, text:i+" "+"friday ".repeat(14)});
    await clickVisualCursor(page,button.x+50,button.y+27);
    if (await page.locator("progress").evaluate(el => (el as HTMLProgressElement).value) !== i) {
      throw Error("Unverified round " + i);
    }
    samples.push(performance.now()-before);
  }
  samples.sort((a,b)=>a-b);
  const result = `30/30 verified · startup ${startup.toFixed(0)} ms · round median ${samples[14].toFixed(1)} ms · p95 ${samples[28].toFixed(1)} ms`;
  console.log(result);
  await page.locator("output").evaluate((el, text) => {el.textContent=text;}, result);
  await page.waitForTimeout(2400); // Display results after timing.
} finally {
  await browser.close();
}
