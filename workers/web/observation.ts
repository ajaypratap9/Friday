import type { Page } from "playwright-core";

export const editableSelector = [
  "input", "textarea", "select", "[contenteditable]", "[role=textbox]",
  "[role=searchbox]", "[role=combobox]", "[role=spinbutton]",
].join(",");

// Never send credentials, reset paths, query parameters or fragment tokens as context.
export function publicOrigin(url: string): string {
  try {
    const parsed = new URL(url);
    return ["http:", "https:"].includes(parsed.protocol) ? parsed.origin : "private";
  } catch { return "private"; }
}

export function publicGoal(goal: string): string {
  const clean = goal.replace(/https?:\/\/[^\s<>"']+/gi, publicOrigin);
  if (/\b(?:password|passcode|otp|pin|cvv|cvc|api[ _-]?key|secret|access[ _-]?token)\s*(?:[=:]|is\b|hai\b|\s+\d)\s*\S+/i.test(clean)) {
    throw new PrivatePage();
  }
  return clean;
}

export class PrivatePage extends Error {
  constructor() { super("Sensitive content detected. Observation stopped. Retry without private data."); }
}

// Check all frames, including cross-origin sign-in widgets. Failed inspection
// during navigation must never be treated as a clean frame.
export async function assertObservable(page: Page): Promise<void> {
  const frames = page.frames();
  if (!frames.length) throw new PrivatePage();
  for (const frame of frames) {
    const url = frame.url();
    if (/(?:^|[./#?&=_-])(?:log[-_]?in|sign[-_]?in|oauth2?|authorize|password|reset[-_]?password|auth|two[-_]?factor|mfa|verify[-_]?code|checkout)(?:[./#?&=_-]|$)/i.test(url)
        || /(?:token|password|secret|api_key|authorization_code)=/i.test(url)) throw new PrivatePage();
    const blocked = await frame.evaluate((selector) => {
      const sensitive = /password|passcode|one.time.code|verification.code|security.code|credit.card|card.number|cc-|otp|cvc|cvv|secret|access.token|api.key|username|log.in|sign.in|\bpin\b/i;
      function check(root: Document | ShadowRoot): boolean {
        for (const field of root.querySelectorAll(selector)) {
          if (field.getAttribute("type") === "hidden") continue;
          const hint = ["type", "id", "name", "autocomplete", "placeholder", "aria-label"]
            .map(a => field.getAttribute(a) ?? "").join(" ");
          if (sensitive.test(hint) || field.getAttribute("type") === "email") return true;
        }
        for (const node of root.querySelectorAll("*")) {
          if (node.shadowRoot && check(node.shadowRoot)) return true;
        }
        return false;
      }
      return check(document);
    }, editableSelector).catch(() => true);
    if (blocked) throw new PrivatePage();
  }
}

export async function maskedFrame(page: Page, quality: number): Promise<string> {
  await assertObservable(page);
  const before = page.url();
  const image = await page.screenshot({
    type: "jpeg", quality, fullPage: false,
    mask: [page.locator(editableSelector + ",iframe,frame")], maskColor: "#25272a",
  });
  await assertObservable(page);
  if (before !== page.url()) throw new PrivatePage();
  return image.toString("base64");
}
