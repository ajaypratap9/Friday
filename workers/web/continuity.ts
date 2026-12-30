import type { ViewportMeasurement } from "./controller.ts";

export type Saved = {
  state: string;
  cursor: number;
  history?: string[];
  repeat_width?: number;
};
export type Measurement = ViewportMeasurement & { artifact?: string };
export class CheckpointStop extends Error {}

export function layoutWidths(prompt: string): number[] {
  const clean = prompt.replace(/https?:\/\/\S+/gi, "");
  if (!/\b(overflow|viewport|responsive|layout)\b/i.test(clean)
      || !/\b(px|pixels?|widths?)\b|\dpx/i.test(clean)
      || /\b(login|submit|checkout|publish|edit|fix)\b/i.test(clean)) return [];
  const values = Array.from(clean.matchAll(/\b(\d{3,4})(?=px\b|\b)/gi), m => Number(m[1]));
  if (values.length > 10 || values.some(n => n < 240 || n > 3840)) return [];
  return [...new Set(values)];
}

export function visibleEvidence(text: string, quote: string): boolean {
  const normalize = (s: string) => s.trim().replace(/\s+/g, " ");
  const proof = normalize(quote);
  return proof.length >= 4 && !/^(?:page )?(?:opened|loaded|loading|done|success)[.!…]*$/i.test(proof)
    && normalize(text).includes(proof);
}

// Measurements are read-only. A crash before recording a sample may safely
// repeat it. Revisions supersede by width, never by the action number.
export async function runLayout(
  widths: number[], saved: Saved,
  measure: (width: number, revision: number) => Promise<Measurement>,
  save: (sample: Measurement, revision: number) => Promise<void>
) {
  const latest = new Map<number, Measurement>();
  for (const row of saved.history ?? []) {
    const match = /^\d+\. viewport (.+)$/.exec(row);
    if (!match) continue;
    const sample = JSON.parse(match[1]) as Measurement;
    if (widths.includes(sample.widthPx)) latest.set(sample.widthPx, sample);
  }
  const todo = widths.filter(w => !latest.has(w));
  if (saved.repeat_width && latest.has(saved.repeat_width)) todo.unshift(saved.repeat_width);
  let revision = saved.cursor;
  for (const width of todo) {
    const sample = await measure(width, ++revision);
    if (sample.widthPx !== width || sample.innerWidth !== width ||
        !Number.isFinite(sample.scrollWidth) || sample.scrollWidth < 1 ||
        sample.overflowPx !== Math.max(0, sample.scrollWidth - width)) throw Error("Invalid measurement");
    await save(sample, revision);
    latest.set(width, sample);
  }
  const results = widths.map(w => latest.get(w)!);
  const partial = results.some(r => r.overflowPx && !r.artifact);
  const report = results.map(r => {
    const size = r.innerWidth + "px · document " + r.scrollWidth + "px";
    if (!r.overflowPx) return size + " · no overflow";
    return size + " · overflow " + r.overflowPx + "px · candidate " + (r.offender || "unknown")
      + " · " + (r.artifact ? "/v1/artifacts/" + r.artifact + "/content" : "screenshot missing");
  }).join("\n");
  return { results, partial, report: report + "\nRead-only check. No deployment." };
}
