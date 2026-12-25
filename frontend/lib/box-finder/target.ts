import { parseScanResult } from "../../composables/utils";
import { normalizeBoxCode } from "../box-code/fields";
import type { MatchingMode } from "../box-code/match";
import { matchRules, type LabelRule } from "../box-code/rules";

/** Everything that identifies the container being looked for. */
export interface BoxTarget {
  /** Lower-cased entity UUIDs. */
  entityIds: string[];
  /** Asset IDs without dashes or leading zeros. */
  assetIds: string[];
  /** Free-text codes, such as a Box Code. */
  codes: string[];
  /** Label payloads recorded as the box's "Box Code Raw Value". */
  rawValues: string[];
  /** Payloads recorded for other boxes only; no rule may claim them for this one. */
  otherRawValues: string[];
}

/** This device's label settings, as the scanner uses them. */
export interface LabelContext {
  rules: LabelRule[];
  mode: MatchingMode;
}

export function emptyTarget(): BoxTarget {
  return { entityIds: [], assetIds: [], codes: [], rawValues: [], otherRawValues: [] };
}

export function normalizeAssetId(value: string): string | null {
  const digits = value.trim().replace(/^#/, "").replace(/-/g, "");
  if (!/^\d+$/.test(digits)) return null;
  return digits.replace(/^0+/, "") || null;
}

/** Text on a label is only an asset ID when written the way HomeBox prints it. */
export function assetIdFromLabel(value: string): string | null {
  const text = value.trim();
  return /^#/.test(text) || /^\d{3}-\d{3,}$/.test(text) ? normalizeAssetId(text) : null;
}

/** Typed input may also be the six digits without the dash. */
export function assetIdFromInput(value: string): string | null {
  const text = value.trim();
  return /^\d{6}$/.test(text) ? normalizeAssetId(text) : assetIdFromLabel(text);
}

function expandUpcE(code: string): string | null {
  const match = code.match(/^([01])(\d{6})(\d)$/);
  if (!match) return null;
  const [, system, body, check] = match as unknown as [string, string, string, string];
  const d = body.split("") as [string, string, string, string, string, string];
  const last = d[5];
  let middle: string;
  if (last === "0" || last === "1" || last === "2") middle = `${d[0]}${d[1]}${last}0000${d[2]}${d[3]}${d[4]}`;
  else if (last === "3") middle = `${d[0]}${d[1]}${d[2]}00000${d[3]}${d[4]}`;
  else if (last === "4") middle = `${d[0]}${d[1]}${d[2]}${d[3]}00000${d[4]}`;
  else middle = `${d[0]}${d[1]}${d[2]}${d[3]}${d[4]}0000${last}`;
  return `${system}${middle}${check}`;
}

/**
 * Comparable forms of a product barcode. Decoders report UPC-A and UPC-E as
 * EAN-13, while the digits printed under the bars are shorter.
 */
export function gtinKeys(value: string): string[] {
  const code = value.trim();
  if (!/^(\d{8}|\d{12,14})$/.test(code)) return [];
  const forms = [code];
  const expanded = code.length === 8 ? expandUpcE(code) : null;
  if (expanded) forms.push(expanded);
  return forms.map(form => form.replace(/^0+/, ""));
}

export type ScannedUrl = { kind: "entity" | "asset"; id: string; sameOrigin: boolean };

export function parseEntityUrl(raw: string): ScannedUrl | null {
  const text = raw.trim();
  let pathname: string;
  let sameOrigin = true;
  if (text.startsWith("/") && !text.startsWith("//")) {
    pathname = text.split(/[?#]/)[0]!;
  } else {
    // "//host/path" names another host, not a path on this one.
    const url = parseScanResult(text.replace(/^\/\//, ""));
    if (!url) return null;
    pathname = url.pathname;
    sameOrigin = url.origin === globalThis.location?.origin;
  }

  // Anchored at the end so installs under a subpath still match.
  const match = pathname.match(/\/(item|location|a)\/([a-z0-9-]+)\/?$/i);
  if (!match) return null;
  const kind = match[1]!.toLowerCase() === "a" ? "asset" : "entity";
  return { kind, id: match[2]!.toLowerCase(), sameOrigin };
}

export function matchesTarget(
  raw: string,
  target: BoxTarget,
  { rules, mode }: LabelContext = { rules: [], mode: "compatible" }
): boolean {
  const text = raw.trim();
  if (!text) return false;

  const url = parseEntityUrl(text);
  if (url?.kind === "entity" && target.entityIds.includes(url.id)) return true;
  if (url?.kind === "asset" && (url.sameOrigin || /^\d{3}-\d{3,}$/.test(url.id))) {
    const assetId = normalizeAssetId(url.id);
    if (assetId && target.assetIds.includes(assetId)) return true;
  }

  const lower = text.toLowerCase();
  if (target.entityIds.includes(lower)) return true;
  const assetId = assetIdFromLabel(text);
  if (assetId && target.assetIds.includes(assetId)) return true;

  if (mode !== "code") {
    if (target.rawValues.some(value => value.trim() === text)) return true;
    // As in the scanner, what was recorded decides before what a label reads as.
    if (target.otherRawValues.some(value => value.trim() === text)) return false;
  }

  // A label that literally is the code counts in every mode; a code read out of a
  // label by a rule does not in strict mode, which trusts recorded values only.
  const read = mode === "strict" ? [text] : [text, ...matchRules(rules, text)];
  return read.some(candidate => {
    const keys = gtinKeys(candidate);
    return target.codes.some(
      code => normalizeBoxCode(code) === normalizeBoxCode(candidate) || gtinKeys(code).some(key => keys.includes(key))
    );
  });
}
