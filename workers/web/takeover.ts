import { randomBytes } from "node:crypto";

export type TakeoverStatus = "automated" | "takeover_paused" | "resumed" | "stopped";

export interface TakeoverAction {
  id: string;
  kind: "click_ref" | "fill_ref" | "navigate" | "snapshot";
  ref?: string;
  url?: string;
  actionToken?: string;
}

export interface SensitiveFieldHint {
  type?: string;
  name?: string;
  id?: string;
  autocomplete?: string;
  originUrl: string;
}

export interface TakeoverSnapshotState {
  state: TakeoverStatus;
  originUrl: string;
  snapshotSuspended: boolean;
  generation: number;
  actionToken: string | null;
  expiresAtMs: number;
  queuedCount: number;
  pauseReasons: string[];
}

const SENSITIVE_NAME_RE = /(pass(word)?|secret|token|otp|pin|cvv|cvc|ssn|auth[-_]?code|api[-_]?key)/i;
const SENSITIVE_AUTOCOMPLETE_RE = /^(current-password|new-password|one-time-code|cc-number|cc-csc)$/i;

export function isSensitiveFieldHint(hint: SensitiveFieldHint): boolean {
  if ((hint.type ?? "").toLowerCase() === "password") {
    return true;
  }
  if (SENSITIVE_AUTOCOMPLETE_RE.test((hint.autocomplete ?? "").trim())) {
    return true;
  }
  const combined = `${hint.name ?? ""} ${hint.id ?? ""}`;
  return SENSITIVE_NAME_RE.test(combined);
}

/**
 * Tracks browser takeover state, suspends screenshots/snapshots during human or
 * login-field input, clears stale queued model actions, and fences resume tokens
 * by monotonic session generation (P09-02).
 */
export class BrowserTakeoverGuard {
  private state: TakeoverStatus = "automated";
  private originUrl = "";
  private snapshotSuspended = false;
  private generation = 1;
  private actionToken: string | null;
  private expiresAtMs: number;
  private queuedActions: TakeoverAction[] = [];
  private pauseReasons: string[] = [];

  constructor(ttlMs = 15 * 60 * 1000) {
    this.actionToken = this.mintToken(1);
    this.expiresAtMs = Date.now() + ttlMs;
  }

  private mintToken(generation: number): string {
    return `act-g${generation}-${randomBytes(6).toString("hex")}`;
  }

  getState(): TakeoverSnapshotState {
    return {
      state: this.state,
      originUrl: this.originUrl,
      snapshotSuspended: this.snapshotSuspended,
      generation: this.generation,
      actionToken: this.actionToken,
      expiresAtMs: this.expiresAtMs,
      queuedCount: this.queuedActions.length,
      pauseReasons: [...this.pauseReasons],
    };
  }

  isPausedOrStopped(): boolean {
    return this.state === "takeover_paused" || this.state === "stopped";
  }

  isSnapshotSuspended(): boolean {
    return this.snapshotSuspended || this.isPausedOrStopped();
  }

  /**
   * Immediately halts queued automation actions and suspends visual capture.
   */
  pauseForTakeover(reason: string, originUrl: string): TakeoverSnapshotState {
    if (this.state === "stopped") {
      return this.getState();
    }
    this.state = "takeover_paused";
    this.originUrl = originUrl || this.originUrl;
    this.snapshotSuspended = true;
    this.queuedActions = [];
    this.actionToken = null;
    this.generation += 1;
    this.pauseReasons.push(reason);
    return this.getState();
  }

  /**
   * Pauses automation when password or authentication input begins (P09-02).
   */
  onSensitiveInputFocus(hint: SensitiveFieldHint): TakeoverSnapshotState {
    if (isSensitiveFieldHint(hint)) {
      return this.pauseForTakeover("SENSITIVE_INPUT_TYPING", hint.originUrl);
    }
    return this.getState();
  }

  /**
   * Ends manual suspension and rotates both generation and short-lived action token.
   */
  resumeAutomation(originUrl?: string, ttlMs = 15 * 60 * 1000): TakeoverSnapshotState {
    if (this.state === "stopped") {
      throw new Error("SESSION_STOPPED: stopped browser session cannot be resumed");
    }
    this.state = "resumed";
    if (originUrl) {
      this.originUrl = originUrl;
    }
    this.snapshotSuspended = false;
    this.generation += 1;
    this.actionToken = this.mintToken(this.generation);
    this.expiresAtMs = Date.now() + ttlMs;
    return this.getState();
  }

  /**
   * Permanently stops the browser session and discards queued actions/tokens.
   */
  stopSession(): TakeoverSnapshotState {
    this.state = "stopped";
    this.snapshotSuspended = true;
    this.queuedActions = [];
    this.actionToken = null;
    this.generation += 1;
    this.pauseReasons.push("OWNER_STOP");
    return this.getState();
  }

  enqueueOrValidateAction(action: TakeoverAction): void {
    if (this.state === "stopped") {
      throw new Error("SESSION_STOPPED: action rejected after session stop");
    }
    if (this.state === "takeover_paused") {
      throw new Error("TAKEOVER_PAUSED: queued automation cleared while human takeover is active");
    }
    if (!this.actionToken || Date.now() > this.expiresAtMs) {
      throw new Error("ACTION_TOKEN_EXPIRED: missing or expired action token");
    }
    if (action.actionToken && action.actionToken !== this.actionToken) {
      throw new Error("STALE_GENERATION_TOKEN: action token belongs to an older session generation");
    }
    this.queuedActions.push(action);
  }

  consumeQueuedActions(): TakeoverAction[] {
    if (this.isPausedOrStopped()) {
      this.queuedActions = [];
      return [];
    }
    const items = [...this.queuedActions];
    this.queuedActions = [];
    return items;
  }

  /**
   * Redacts any secret-bearing fields and guarantees zero credential leakage when snapshots are suspended.
   */
  sanitizeDomCapture(fields: Array<{ name?: string; id?: string; type?: string; autocomplete?: string; value?: string }>): {
    captured: boolean;
    suspended: boolean;
    redactedCount: number;
    safeFields: Array<{ name: string; type: string; valueMasked: boolean; preview: string }>;
  } {
    if (this.isSnapshotSuspended()) {
      return {
        captured: false,
        suspended: true,
        redactedCount: fields.length,
        safeFields: [],
      };
    }
    let redactedCount = 0;
    const safeFields = fields.map((f) => {
      const sensitive = isSensitiveFieldHint({
        name: f.name,
        id: f.id,
        type: f.type,
        autocomplete: f.autocomplete,
        originUrl: this.originUrl,
      });
      if (sensitive) {
        redactedCount += 1;
      }
      return {
        name: f.name || f.id || "field",
        type: f.type || "text",
        valueMasked: sensitive,
        preview: sensitive ? "[REDACTED]" : (f.value ?? "").slice(0, 64),
      };
    });
    return {
      captured: true,
      suspended: false,
      redactedCount,
      safeFields,
    };
  }
}
