import { describe, expect, it } from "vitest";

import type { EntitySummary } from "./api/types/data-contracts";
import {
  countLocations,
  getSelectedItems,
  matchesListing,
  needsArchiveChange,
  pruneSelection,
  runSequentially,
  spansPages,
} from "./item-selection";

const item = (id: string, archived = false, isLocation = false) =>
  ({ id, archived, entityType: { isLocation } }) as unknown as EntitySummary;

const table = (selected: EntitySummary[], allMatching?: EntitySummary[] | null) =>
  ({
    options: { meta: allMatching === undefined ? undefined : { allMatching: () => allMatching } },
    getSelectedRowModel: () => ({ rows: selected.map(original => ({ original })) }),
  }) as unknown as Parameters<typeof getSelectedItems>[0];

describe("getSelectedItems", () => {
  it("returns the selected rows", () => {
    expect(getSelectedItems(table([item("a")])).map(i => i.id)).toEqual(["a"]);
    expect(getSelectedItems(table([item("a")], null)).map(i => i.id)).toEqual(["a"]);
  });

  it("returns every match when all matching items are selected", () => {
    expect(getSelectedItems(table([item("a")], [item("a"), item("b")])).map(i => i.id)).toEqual(["a", "b"]);
  });
});

describe("spansPages", () => {
  const paged = (selected: string[], listed: string[], allMatching: EntitySummary[] | null = null) =>
    ({
      options: { meta: { allMatching: () => allMatching } },
      getRowModel: () => ({ rows: listed.map(id => ({ id })) }),
      getSelectedRowModel: () => ({ rows: selected.map(id => ({ id })) }),
    }) as unknown as Parameters<typeof spansPages>[0];

  it("is false while everything selected is on the listed page", () => {
    expect(spansPages(paged(["a"], ["a", "b"]))).toBe(false);
  });

  it("is true for a selection reaching other pages, however they are paginated", () => {
    expect(spansPages(paged(["a", "c"], ["a", "b"]))).toBe(true);
    expect(spansPages(paged(["a"], ["a"], [item("a"), item("c")]))).toBe(true);
  });
});

describe("matchesListing", () => {
  it("accepts results that agree with the listed page and total", () => {
    expect(matchesListing([item("a"), item("b")], [item("a")], 2)).toBe(true);
  });

  it("rejects results that lost a listed entry or changed in number", () => {
    expect(matchesListing([item("b"), item("c")], [item("a")], 2)).toBe(false);
    expect(matchesListing([item("a"), item("b"), item("c")], [item("a")], 2)).toBe(false);
  });
});

describe("pruneSelection", () => {
  it("drops ids that are no longer listed", () => {
    expect(pruneSelection({ a: true, b: true }, ["b", "c"])).toEqual({ b: true });
  });

  it("returns the same object when nothing is dropped", () => {
    const selection = { a: true };
    expect(pruneSelection(selection, ["a", "b"])).toBe(selection);
  });
});

describe("needsArchiveChange", () => {
  it("keeps only the items the action would change", () => {
    const items = [item("a"), item("b", true)];
    expect(needsArchiveChange(items, true).map(i => i.id)).toEqual(["a"]);
    expect(needsArchiveChange(items, false).map(i => i.id)).toEqual(["b"]);
  });
});

describe("countLocations", () => {
  it("counts the locations among the items", () => {
    expect(countLocations([item("a"), item("b", false, true)])).toBe(1);
  });
});

describe("runSequentially", () => {
  it("never overlaps two calls", async () => {
    let running = 0;
    let peak = 0;
    const result = await runSequentially([1, 2, 3], async () => {
      peak = Math.max(peak, ++running);
      await new Promise(resolve => setTimeout(resolve, 1));
      running--;
      return {};
    });
    expect(peak).toBe(1);
    expect(result).toEqual({ succeeded: 3, failed: 0 });
  });

  it("counts returned and thrown errors and keeps going", async () => {
    const seen: number[] = [];
    const result = await runSequentially([1, 2, 3, 4], async v => {
      seen.push(v);
      if (v === 2) return { error: true };
      if (v === 3) throw new Error("offline");
      return { error: false };
    });
    expect(seen).toEqual([1, 2, 3, 4]);
    expect(result).toEqual({ succeeded: 2, failed: 2 });
  });
});
