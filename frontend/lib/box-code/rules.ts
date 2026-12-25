/**
 * Rules that say how a third-party QR label encodes its box code, learned from
 * one sample label and checked against a second one.
 */
import { parseScanResult } from "../../composables/utils";
import { normalizeBoxCode } from "./fields";

export type Pattern =
  | { type: "query"; host: string; path: string; param: string }
  /** `null` marks a part that differs from label to label. */
  | { type: "path"; host: string; segments: (string | null)[]; index: number }
  | { type: "delimited"; delimiter: string; parts: (string | null)[]; index: number }
  | { type: "affix"; prefix: string; suffix: string };

export interface LabelRule {
  id: string;
  name: string;
  enabled: boolean;
  pattern: Pattern;
  /** The two labels the rule was made from, used to find overlapping rules. */
  samples: string[];
}

export type InferError = "empty" | "not_found" | "ambiguous" | "whole_value" | "too_broad";
export type VerifyError = "same_label" | "no_match" | "same_code" | "too_broad";

export const DELIMITERS = ["|", ";", ",", "\t", ":", "#", "=", "/", " ", "_", "-"];

export function safeDecode(value: string): string {
  try {
    return decodeURIComponent(value);
  } catch {
    return value;
  }
}

/**
 * A label payload that is a web address. Stricter than the scanner's parser:
 * without a scheme the host has to look like one, so that "SITE1/BIN-001" stays
 * plain text.
 */
export function parseLabelUrl(raw: string): URL | null {
  const value = raw.trim();
  if (!/^https?:\/\//i.test(value)) {
    const host = value.split(/[/?#]/)[0]!;
    if (!/^(localhost|[^\s|;,]+\.[a-z]{2,}|[^\s|;,]+:\d+|\d+(\.\d+){3})(:\d+)?$/i.test(host)) return null;
  }
  return parseScanResult(value);
}

const segmentsOf = (url: URL) => url.pathname.split("/").filter(Boolean).map(safeDecode);

/** The parts of a label a user might pick as the code. */
export function codeSuggestions(raw: string): string[] {
  const value = raw.trim();
  const url = parseLabelUrl(value);
  let parts: string[];
  if (url) parts = [...url.searchParams.values(), ...segmentsOf(url)];
  else parts = value.split(/[|;,\t:#=/ ]/);
  return [...new Set(parts.map(p => p.trim()).filter(p => p && p !== value))];
}

const hasFixedPart = (parts: (string | null)[], index: number) => parts.some((p, i) => i !== index && !!p);

export function extractCode(pattern: Pattern, raw: string): string | null {
  const value = raw.trim();
  const found = (code: string | null | undefined) => code?.trim() || null;

  if (pattern.type === "affix") {
    const { prefix, suffix } = pattern;
    if (value.length <= prefix.length + suffix.length) return null;
    if (!value.startsWith(prefix) || !value.endsWith(suffix)) return null;
    return found(value.slice(prefix.length, value.length - suffix.length));
  }

  if (pattern.type === "delimited") {
    const parts = value.split(pattern.delimiter);
    if (parts.length !== pattern.parts.length) return null;
    if (!pattern.parts.every((p, i) => i === pattern.index || p === null || p === parts[i])) return null;
    return found(parts[pattern.index]);
  }

  const url = parseLabelUrl(value);
  if (!url || url.host !== pattern.host) return null;
  if (pattern.type === "query") {
    return url.pathname === pattern.path ? found(url.searchParams.get(pattern.param)) : null;
  }
  const segments = segmentsOf(url);
  if (segments.length !== pattern.segments.length) return null;
  if (!pattern.segments.every((p, i) => i === pattern.index || p === null || p === segments[i])) return null;
  return found(segments[pattern.index]);
}

function inferAffix(value: string, code: string): { pattern: Pattern } | { error: InferError } {
  const start = value.indexOf(code);
  if (start === -1) return { error: "not_found" };
  if (value.indexOf(code, start + 1) !== -1) return { error: "ambiguous" };
  const prefix = value.slice(0, start);
  const suffix = value.slice(start + code.length);
  const literal = prefix + suffix;
  // The whole value is the code: plain Box Code matching already handles that.
  if (!literal) return { error: "whole_value" };
  // "0" as a prefix would claim half of all product barcodes.
  if (literal.length < 3 || !/\D/.test(literal)) return { error: "too_broad" };
  return { pattern: { type: "affix", prefix, suffix } };
}

const positions = (parts: string[], code: string) => parts.flatMap((p, i) => (p === code ? [i] : []));

/** Works out a pattern from a sample label and the code the user read off it. */
export function inferPattern(sample: string, code: string): { pattern: Pattern } | { error: InferError } {
  const value = sample.trim();
  const wanted = code.trim();
  if (!value || !wanted) return { error: "empty" };
  if (value === wanted) return { error: "whole_value" };

  const url = parseLabelUrl(value);
  if (url) {
    const params = [...url.searchParams].filter(([, v]) => v === wanted);
    const segments = segmentsOf(url);
    const indexes = positions(segments, wanted);
    if (params.length + indexes.length > 1) return { error: "ambiguous" };
    if (params.length) {
      const param = params[0]![0];
      // A repeated parameter name can only be read by its first value.
      if (url.searchParams.get(param) !== wanted) return { error: "ambiguous" };
      return { pattern: { type: "query", host: url.host, path: url.pathname, param } };
    }
    if (indexes.length) {
      const index = indexes[0]!;
      const fixed = segments.map((s, i) => (i === index ? null : s));
      return { pattern: { type: "path", host: url.host, segments: fixed, index } };
    }
    return inferAffix(value, wanted);
  }

  for (const delimiter of DELIMITERS) {
    const parts = value.split(delimiter);
    if (parts.length < 2) continue;
    const indexes = positions(parts, wanted);
    if (indexes.length > 1) return { error: "ambiguous" };
    if (indexes.length === 0) continue;
    const index = indexes[0]!;
    const fixed = parts.map((p, i) => (i === index ? null : p));
    if (!hasFixedPart(fixed, index)) return { error: "too_broad" };
    return { pattern: { type: "delimited", delimiter, parts: fixed, index } };
  }
  return inferAffix(value, wanted);
}

/** Lets parts that differ between the two labels vary; they are not part of the format. */
function widen(pattern: Pattern, sample: string): Pattern {
  if (pattern.type === "path") {
    const url = parseLabelUrl(sample);
    if (!url) return pattern;
    const other = segmentsOf(url);
    if (other.length !== pattern.segments.length) return pattern;
    return { ...pattern, segments: pattern.segments.map((p, i) => (p === other[i] ? p : null)) };
  }
  if (pattern.type === "delimited") {
    const other = sample.trim().split(pattern.delimiter);
    if (other.length !== pattern.parts.length) return pattern;
    return { ...pattern, parts: pattern.parts.map((p, i) => (p === other[i] ? p : null)) };
  }
  return pattern;
}

/** Checks a pattern against a second label from the same roll. */
export function verifyPattern(
  pattern: Pattern,
  first: string,
  firstCode: string,
  second: string
): { pattern: Pattern; code: string } | { error: VerifyError } {
  if (first.trim() === second.trim()) return { error: "same_label" };
  const widened = widen(pattern, second);
  const code = extractCode(widened, second);
  if (!code) return { error: "no_match" };
  if (normalizeBoxCode(code) === normalizeBoxCode(firstCode)) return { error: "same_code" };
  if (widened.type === "delimited" && !hasFixedPart(widened.parts, widened.index)) return { error: "too_broad" };
  return { pattern: widened, code };
}

export interface RuleConflict {
  rule: LabelRule;
  /** "duplicate" reads the same code from a shared label, "conflict" another. */
  kind: "duplicate" | "conflict";
}

/** The first enabled rule that also claims one of the candidate's labels, or has one claimed by it. */
export function findConflict(candidate: LabelRule, rules: LabelRule[]): RuleConflict | null {
  let duplicate: RuleConflict | null = null;
  for (const rule of rules) {
    if (!rule.enabled || rule.id === candidate.id) continue;
    for (const sample of [...candidate.samples, ...rule.samples]) {
      const theirs = extractCode(rule.pattern, sample);
      const ours = extractCode(candidate.pattern, sample);
      if (!theirs || !ours) continue;
      if (normalizeBoxCode(theirs) !== normalizeBoxCode(ours)) return { rule, kind: "conflict" };
      duplicate ??= { rule, kind: "duplicate" };
    }
  }
  return duplicate;
}

/** Every code the enabled rules read from a payload. */
export function matchRules(rules: LabelRule[], raw: string): string[] {
  const codes = new Map<string, string>();
  for (const rule of rules) {
    if (!rule.enabled) continue;
    const code = extractCode(rule.pattern, raw);
    if (code) codes.set(normalizeBoxCode(code), code);
  }
  return [...codes.values()];
}

function isPattern(p: unknown): p is Pattern {
  if (!p || typeof p !== "object") return false;
  const o = p as Record<string, unknown>;
  const str = (...keys: string[]) => keys.every(k => typeof o[k] === "string");
  const parts = (key: string) =>
    Array.isArray(o[key]) &&
    (o[key] as unknown[]).every(v => v === null || typeof v === "string") &&
    Number.isInteger(o.index);
  if (o.type === "query") return str("host", "path", "param");
  if (o.type === "path") return str("host") && parts("segments");
  if (o.type === "delimited") return str("delimiter") && o.delimiter !== "" && parts("parts");
  return o.type === "affix" && str("prefix", "suffix") && `${o.prefix}${o.suffix}` !== "";
}

/** What was stored, without anything that is not a rule. */
export function sanitizeRules(raw: unknown): LabelRule[] {
  if (!Array.isArray(raw)) return [];
  return raw.filter(
    (r): r is LabelRule =>
      !!r &&
      typeof r.id === "string" &&
      typeof r.name === "string" &&
      typeof r.enabled === "boolean" &&
      Array.isArray(r.samples) &&
      r.samples.every((s: unknown) => typeof s === "string") &&
      isPattern(r.pattern)
  );
}
