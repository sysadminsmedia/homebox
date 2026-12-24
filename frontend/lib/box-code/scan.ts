/** What a scanned payload means, before anything is asked of the server. */
import { parseScanResult } from "../../composables/utils";
import type { BoxDraft } from "./fields";
import { matchRules, parseLabelUrl, type LabelRule } from "./rules";

export const scannedPath = (url: URL) => url.pathname.replace(/[^a-zA-Z0-9-_/]/g, "");

/** The codes a payload may stand for: what the rules read, else the payload itself. */
export function boxCandidates(raw: string, rules: LabelRule[]): string[] {
  const codes = matchRules(rules, raw);
  return codes.length ? codes : [raw.trim()];
}

export type ScanTarget =
  /** A link into this server. */
  | { kind: "navigate"; path: string }
  /** Something to look up; `path` is where a web address led before box codes existed. */
  | { kind: "box"; ruleMatched: boolean; codes: string[]; path?: string };

export function resolveScan(raw: string, rules: LabelRule[], origin: string | undefined): ScanTarget {
  const url = parseScanResult(raw);
  const path = url?.pathname.startsWith("/") ? scannedPath(url) : undefined;
  if (url && path !== undefined && url.origin === origin) return { kind: "navigate", path };
  return { kind: "box", ruleMatched: matchRules(rules, raw).length > 0, codes: boxCandidates(raw, rules), path };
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
