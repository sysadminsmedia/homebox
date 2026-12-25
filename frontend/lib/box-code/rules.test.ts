import { describe, expect, test } from "vitest";
import {
  codeSuggestions,
  extractCode,
  findConflict,
  inferPattern,
  matchRules,
  parseLabelUrl,
  sanitizeRules,
  verifyPattern,
  type LabelRule,
  type Pattern,
} from "./rules";

function learn(first: string, code: string, second: string) {
  const inferred = inferPattern(first, code);
  if ("error" in inferred) throw new Error(inferred.error);
  const verified = verifyPattern(inferred.pattern, first, code, second);
  if ("error" in verified) throw new Error(verified.error);
  return verified;
}

const rule = (id: string, pattern: Pattern, samples: string[], enabled = true): LabelRule => ({
  id,
  name: id,
  enabled,
  pattern,
  samples,
});

describe("pattern inference", () => {
  test("URL query parameter", () => {
    const { pattern, code } = learn(
      "https://labels.example.com/box?id=2ZQJ9",
      "2ZQJ9",
      "https://labels.example.com/box?id=7KMN2&s=1"
    );
    expect(pattern).toEqual({ type: "query", host: "labels.example.com", path: "/box", param: "id" });
    expect(code).toBe("7KMN2");
    expect(extractCode(pattern, "https://other.example.com/box?id=7KMN2")).toBeNull();
    expect(extractCode(pattern, "labels.example.com/box?id=AB")).toBe("AB");
  });

  test("URL path segment, letting parts that differ vary", () => {
    const { pattern, code } = learn("https://x.io/b/2ZQJ9/aaa", "2ZQJ9", "https://x.io/b/7KMN2/bbb");
    expect(pattern).toMatchObject({ type: "path", index: 1, segments: ["b", null, null] });
    expect(code).toBe("7KMN2");
    expect(extractCode(pattern, "https://x.io/c/7KMN2/bbb")).toBeNull();
  });

  test("delimiter-separated component", () => {
    const { pattern, code } = learn("WAREHOUSE|BIN-001|V1", "BIN-001", "WAREHOUSE|BIN-002|V1");
    expect(pattern).toEqual({ type: "delimited", delimiter: "|", parts: ["WAREHOUSE", null, "V1"], index: 1 });
    expect(code).toBe("BIN-002");
    expect(extractCode(pattern, "OFFICE|BIN-002|V1")).toBeNull();
  });

  test("a slash in plain text is a delimiter, not a web address", () => {
    expect(parseLabelUrl("SITE1/BIN-001")).toBeNull();
    const { pattern } = learn("SITE1/BIN-001", "BIN-001", "SITE1/BIN-002");
    expect(pattern.type).toBe("delimited");
    expect(extractCode(pattern, "SITE9/Q")).toBeNull();
  });

  test("raw prefix and suffix", () => {
    const { pattern, code } = learn("TOTE2ZQJ9END", "2ZQJ9", "TOTE7KMN2END");
    expect(pattern).toEqual({ type: "affix", prefix: "TOTE", suffix: "END" });
    expect(code).toBe("7KMN2");
  });

  test("explains what cannot be learned", () => {
    expect(inferPattern("ABC", "ABC")).toEqual({ error: "whole_value" });
    expect(inferPattern("ABC", "Z")).toEqual({ error: "not_found" });
    expect(inferPattern("", "Z")).toEqual({ error: "empty" });
    expect(inferPattern("A|1|1", "1")).toEqual({ error: "ambiguous" });
    expect(inferPattern("https://x.io/1?id=1", "1")).toEqual({ error: "ambiguous" });
    expect(inferPattern("0123456", "123456")).toEqual({ error: "too_broad" });
  });

  test("the second label has to prove the rule", () => {
    const { pattern } = inferPattern("WH|BIN-001", "BIN-001") as { pattern: Pattern };
    expect(verifyPattern(pattern, "WH|BIN-001", "BIN-001", "WH|BIN-001")).toEqual({ error: "same_label" });
    expect(verifyPattern(pattern, "WH|BIN-001", "BIN-001", "WH|bin-001")).toEqual({ error: "same_code" });
    expect(verifyPattern(pattern, "WH|BIN-001", "BIN-001", "nothing")).toEqual({ error: "no_match" });
    // With no part in common every two-part value would match.
    expect(verifyPattern(pattern, "WH|BIN-001", "BIN-001", "XX|BIN-002")).toEqual({ error: "too_broad" });
  });

  test("suggests the parts of a label", () => {
    expect(codeSuggestions("https://x.io/box?id=2ZQJ9")).toEqual(["2ZQJ9", "box"]);
    expect(codeSuggestions("WH|BIN-001")).toEqual(["WH", "BIN-001"]);
  });

  test("survives malformed escapes", () => {
    expect(() =>
      extractCode({ type: "path", host: "x.io", segments: [null], index: 0 }, "https://x.io/%E0%A4%A")
    ).not.toThrow();
  });
});

describe("rules", () => {
  const query = rule("query", { type: "query", host: "x.io", path: "/b", param: "id" }, [
    "https://x.io/b?id=1",
    "https://x.io/b?id=2",
  ]);

  test("conflicts and duplicates with enabled rules", () => {
    const same = rule("same", { type: "affix", prefix: "https://x.io/b?id=", suffix: "" }, query.samples);
    expect(findConflict(same, [query])).toMatchObject({ kind: "duplicate", rule: { id: "query" } });
    const other = rule("other", { type: "affix", prefix: "https://x.io/", suffix: "" }, ["https://x.io/zzz"]);
    expect(findConflict(other, [query])).toMatchObject({ kind: "conflict" });
    expect(findConflict(same, [{ ...query, enabled: false }])).toBeNull();
    expect(findConflict(query, [query])).toBeNull();
    const unrelated = rule("u", { type: "delimited", delimiter: "|", parts: ["WH", null], index: 1 }, ["WH|a"]);
    expect(findConflict(unrelated, [query])).toBeNull();
  });

  test("collects the distinct codes of enabled rules", () => {
    const affix = rule("affix", { type: "affix", prefix: "https://x.io/b?id=", suffix: "" }, []);
    expect(matchRules([query, affix], "https://x.io/b?id=ab")).toEqual(["ab"]);
    expect(matchRules([{ ...query, enabled: false }], "https://x.io/b?id=ab")).toEqual([]);
  });

  test("drops anything stored that is not a rule", () => {
    expect(sanitizeRules([query, null, { id: "x" }, { ...query, pattern: { type: "affix" } }])).toEqual([query]);
    expect(sanitizeRules("nope")).toEqual([]);
  });
});
