import { describe, expect, test } from "vitest";
import type { EntityFieldData } from "../api/types/data-contracts";
import {
  draftFrom,
  editorFields,
  mergeManaged,
  normalizeBoxCode,
  overrideTemplate,
  pairError,
  readBoxCode,
  resolveDraft,
  splitManaged,
  writeBoxCode,
} from "./fields";

const field = (name: string, textValue: string, extra: Partial<EntityFieldData> = {}): EntityFieldData => ({
  id: `id-${name}-${textValue}`,
  name,
  type: "text",
  textValue,
  numberValue: 0,
  booleanValue: false,
  timeValue: "",
  ...extra,
});

const colour = field("Colour", "red");
const weight = field("Weight", "", { type: "number", numberValue: 4 });
const fragile = field("Fragile", "", { type: "boolean", booleanValue: true });
const stored = [colour, field("Box Code", "A1"), weight, field("Box Code Raw Value", "x?id=A1"), fragile];

describe("box code fields", () => {
  test("normalises case and spacing", () => {
    expect(normalizeBoxCode("  bin   7 ")).toBe("BIN 7");
  });

  test("reads the pair", () => {
    expect(readBoxCode(stored)).toEqual({ code: "A1", raw: "x?id=A1" });
    expect(readBoxCode(null)).toEqual({ code: "", raw: "" });
  });

  test("writing keeps every unrelated field as it was, of any type", () => {
    const next = writeBoxCode(stored, { code: "B2", raw: "" });
    expect(next.slice(1)).toEqual([colour, weight, fragile]);
    expect(next.slice(1).every((f, i) => f === [colour, weight, fragile][i])).toBe(true);
    expect(next[0]).toEqual({ name: "Box Code", type: "text", textValue: "B2", numberValue: 0, booleanValue: false });
  });

  test("managed rows never carry ids, so a save cannot aim at a deleted row", () => {
    const cleared = writeBoxCode(stored, { code: "", raw: "" });
    expect(cleared).toEqual([colour, weight, fragile]);
    const retyped = writeBoxCode(cleared, { code: "C3", raw: "" });
    expect(retyped[0]!.textValue).toBe("C3");
    expect("id" in retyped[0]!).toBe(false);
  });

  test("drops exact repeats and renames a second field with another value", () => {
    const fields = [field("Box Code", "A1"), field("Box Code", "A1", { id: "2" }), field("Box Code", "Z9")];
    const { pair, others } = splitManaged(fields);
    expect(pair.code).toBe("A1");
    expect(others.map(f => f.textValue)).toEqual(["Z9"]);
    const merged = mergeManaged(others, pair);
    expect(merged.map(f => [f.name, f.textValue])).toEqual([
      ["Box Code", "A1"],
      ["Box Code (other)", "Z9"],
    ]);
    expect(merged.some(f => "id" in f)).toBe(false);
    // Removing the code must not let the second value take its place.
    expect(readBoxCode(writeBoxCode(fields, { code: "", raw: "" })).code).toBe("");
  });

  test("a repeat renamed after a save is still recreated, not updated", () => {
    const others = [field("Box Code", "Z9")];
    const duplicates = new Set([others[0]!.id]);
    others[0]!.name = "Previous Box";
    const { fields } = editorFields(others, draftFrom({ code: "A1", raw: "" }), duplicates);
    expect(fields!.map(f => [f.name, "id" in f])).toEqual([
      ["Box Code", false],
      ["Previous Box", false],
    ]);
  });

  test("an entered code does not inherit a template's label value", () => {
    const template = [{ name: "Box Code Raw Value", type: "text" }];
    expect(overrideTemplate([], { code: "B2", raw: "" }, template)).toMatchObject([
      { name: "Box Code Raw Value", textValue: "" },
    ]);
    expect(overrideTemplate([], { code: "B2", raw: "x" }, template)).toEqual([]);
    expect(overrideTemplate([], { code: "", raw: "" }, template)).toEqual([]);
    expect(overrideTemplate([], { code: "B2", raw: "" }, [])).toEqual([]);
  });

  test("converts a managed field of another type instead of blanking it", () => {
    const numeric = [field("Box Code", "", { type: "number", numberValue: 42 })];
    expect(writeBoxCode(numeric, readBoxCode(numeric))[0]).toMatchObject({ type: "text", textValue: "42" });
  });

  test("rejects values over the server's byte limit", () => {
    expect(pairError({ code: "é".repeat(251), raw: "" })).toBe("too_long");
    expect(pairError({ code: "a".repeat(500), raw: "" })).toBeNull();
  });
});

describe("drafts", () => {
  const anchor = { code: "A1", raw: "x?id=A1" };

  test("keeps the raw value only with the code it was read with", () => {
    expect(resolveDraft({ code: " a1 ", anchor })).toEqual({ code: "a1", raw: "x?id=A1" });
    expect(resolveDraft({ code: "A", anchor })).toEqual({ code: "A", raw: "" });
    expect(resolveDraft({ code: "", anchor })).toEqual({ code: "", raw: "" });
  });

  test("a label no rule reads can be given a readable name", () => {
    expect(resolveDraft({ code: "Garage", anchor: { code: "zz", raw: "zz" }, sticky: true })).toEqual({
      code: "Garage",
      raw: "zz",
    });
  });

  test("an untouched editor sends the pair again, as the sync toggle does", () => {
    const { pair, others } = splitManaged(stored);
    const { fields } = editorFields(others, draftFrom(pair), new Set());
    expect(readBoxCode(fields!)).toEqual(pair);
    expect(fields).toHaveLength(5);
  });

  test("refuses a custom field renamed to a managed name", () => {
    const draft = draftFrom({ code: "", raw: "" });
    expect(editorFields([field("Box Code", "q")], draft, new Set()).error).toBe("reserved_name");
    expect(editorFields([field("Box Code", "q")], draft, new Set(["id-Box Code-q"])).error).toBeUndefined();
    expect(editorFields([field("Box Code Size", "q")], draft, new Set()).error).toBeUndefined();
  });
});
