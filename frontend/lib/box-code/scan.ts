/** What a scanned payload means, before anything is asked of the server. */
import { parseScanResult } from "../../composables/utils";
import { scanDestination } from "../scan/classify";
import type { BoxDraft } from "./fields";
import { matchRules, parseLabelUrl, type LabelRule } from "./rules";

/** The codes a payload may stand for: what the rules read, else the payload itself. */
export function boxCandidates(raw: string, rules: LabelRule[]): string[] {
  const codes = matchRules(rules, raw);
  return codes.length ? codes : [raw.trim()];
}

export type ScanTarget =
  /** A link into this server. */
  | { kind: "navigate"; path: string }
  /** Something to look up; `path` is where the code leads if no box claims it. */
  | { kind: "box"; ruleMatched: boolean; codes: string[]; path?: string };

export function resolveScan(
  raw: string,
  format: string,
  rules: LabelRule[],
  { origin, base }: { origin?: string; base?: string }
): ScanTarget {
  const path = scanDestination(raw, format, base) ?? undefined;
  // Only this server's own links are beyond doubt. A foreign address or bare digits
  // may be a box label before they are a page or an asset ID.
  const own = raw.startsWith("/") || parseScanResult(raw)?.origin === origin;
  if (path !== undefined && own) return { kind: "navigate", path };
  return { kind: "box", ruleMatched: matchRules(rules, raw).length > 0, codes: boxCandidates(raw, rules), path };
}

/**
 * Where the scanner goes once the lookup has answered. A label a rule reads is a
 * box even when the lookup failed: its address is not a page of this app, and the
 * box view reports the failure.
 */
export function afterLookup(
  target: Extract<ScanTarget, { kind: "box" }>,
  { found, isProduct }: { found: number; isProduct: boolean }
): "box" | "path" | "stay" {
  if (found) return "box";
  if (isProduct) return "stay";
  if (target.ruleMatched) return "box";
  return target.path !== undefined ? "path" : "stay";
}

/** The draft a label scanned into a Box Code input gives. */
export function scannedDraft(raw: string, rules: LabelRule[]): { draft: BoxDraft; unknownUrl: boolean } {
  const [code] = matchRules(rules, raw);
  if (code) return { draft: { code, anchor: { code, raw } }, unknownUrl: false };
  const whole = raw.trim();
  return { draft: { code: whole, anchor: { code: whole, raw }, sticky: true }, unknownUrl: !!parseLabelUrl(raw) };
}

/** How long a label whose lookup failed is left alone before it is asked about again. */
export const RETRY_AFTER_MS = 3000;
/** How long an unseen label stays suppressed before returning it to view re-processes it. */
export const FORGET_AFTER_MS = 1500;

/**
 * Keeps the camera from asking about the same label over and over: settled
 * labels stay suppressed while they remain in view (and briefly after leaving),
 * so multiple codes in one frame do not evict each other while panning away
 * from A to B and back to A re-processes A. Labels whose lookup failed back off
 * independently per payload.
 */
export function createScanGuard(now: () => number = Date.now) {
  const missed = new Map<string, number>();
  const failed = new Map<string, number>();
  let session = 0;

  function prune(t: number) {
    for (const [raw, lastSeen] of missed) {
      if (t - lastSeen >= FORGET_AFTER_MS) missed.delete(raw);
    }
    for (const [raw, until] of failed) {
      if (t >= until) failed.delete(raw);
    }
  }

  return {
    /** Expires unseen labels, then refreshes visibility timestamps for codes in the current frame. */
    observe(raws: Iterable<string>) {
      const t = now();
      prune(t);
      for (const raw of raws) {
        if (missed.has(raw)) missed.set(raw, t);
      }
    },
    shouldProcess(raw: string) {
      const t = now();
      prune(t);
      return !missed.has(raw) && !failed.has(raw);
    },
    markMissed: (raw: string) => void missed.set(raw, now()),
    markFailed: (raw: string) => void failed.set(raw, now() + RETRY_AFTER_MS),
    /** A new or closed scanner: forget, and make earlier lookups stale. */
    reset() {
      missed.clear();
      failed.clear();
      session++;
    },
    ticket() {
      const mine = session;
      return () => mine === session;
    },
  };
}
