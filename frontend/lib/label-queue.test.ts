import { beforeEach, describe, expect, it } from "vitest";

import { addEntries, consumeCopy, groupByWidth, sanitize, setCopies, tapeDots, type NewEntry } from "./label-queue";

let ids = 0;
const newId = () => String(++ids);
beforeEach(() => (ids = 0));

const a = (copies: number): NewEntry => ({ templateId: "t1", kind: "item", entityId: "a", name: "A", copies });

describe("addEntries", () => {
  it("merges the same template and entity, capped at 100", () => {
    const q = addEntries(addEntries([], [a(60)], newId), [a(60)], newId);
    expect(q).toHaveLength(1);
    expect(q[0]!.copies).toBe(100);
  });

  it("keeps the same entity on another template apart", () => {
    expect(addEntries([], [a(1), { ...a(1), templateId: "t2" }], newId)).toHaveLength(2);
  });
});

describe("copies", () => {
  it("clamps to 1..100", () => {
    const q = addEntries([], [a(2)], newId);
    expect(setCopies(q, "1", 0)[0]!.copies).toBe(1);
    expect(setCopies(q, "1", 500)[0]!.copies).toBe(100);
    expect(setCopies(q, "1", NaN)[0]!.copies).toBe(1);
  });

  it("consumes one copy at a time and ignores unknown ids", () => {
    const q = addEntries([], [a(2)], newId);
    expect(consumeCopy(q, "1")[0]!.copies).toBe(1);
    expect(consumeCopy(consumeCopy(q, "1"), "1")).toEqual([]);
    expect(consumeCopy(q, "gone")).toEqual(q);
  });
});

describe("groupByWidth", () => {
  it("groups by width, narrowest first, keeping queue order", () => {
    const widths: Record<string, number> = { wide: 24, narrow: 12, narrow2: 12 };
    const q = addEntries(
      [],
      ["wide", "narrow", "deleted", "narrow2"].map((templateId, i) => ({ ...a(i + 1), templateId })),
      newId
    );
    const { groups, unprintable } = groupByWidth(q, id => widths[id]);
    expect(groups.map(g => [g.tapeMm, g.entries.map(e => e.templateId), g.labels])).toEqual([
      [12, ["narrow", "narrow2"], 6],
      [24, ["wide"], 1],
    ]);
    expect(unprintable.map(e => e.templateId)).toEqual(["deleted"]);
  });
});

describe("tapeDots", () => {
  it("is the dots the printer takes across each preset tape, at 180 dpi", () => {
    expect([tapeDots(10.8), tapeDots(18.1)]).toEqual([76, 128]);
  });
});

describe("sanitize", () => {
  it("drops anything that is not an entry", () => {
    const valid = { id: "9", ...a(2) };
    expect(sanitize("nonsense")).toEqual([]);
    expect(sanitize([null, { id: "1" }, { ...valid, copies: -3 }, { ...valid, kind: "tag" }, valid])).toEqual([valid]);
  });

  it("drops empty and repeated ids, which would share one confirmation", () => {
    const valid = { id: "9", ...a(2) };
    expect(sanitize([{ ...valid, id: "" }, valid, { ...valid, entityId: "b" }])).toEqual([valid]);
  });
});
