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

/**
 * A camera decodes the same label many times a second. This remembers the one
 * that led nowhere, so that it is not looked up again until something else is
 * seen or the scanner is reopened.
 */
export function createScanGuard() {
  let missed: string | null = null;
  let session = 0;
  return {
    shouldProcess: (raw: string) => raw !== missed,
    markMissed: (raw: string) => (missed = raw),
    /** A new or closed scanner: forget, and make earlier lookups stale. */
    reset() {
      missed = null;
      session++;
    },
    ticket() {
      const mine = session;
      return () => mine === session;
    },
  };
}
