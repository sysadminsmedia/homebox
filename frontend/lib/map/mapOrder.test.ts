import { describe, expect, test } from "vitest";
import type { EntityFieldData } from "~~/lib/api/types/data-contracts";
import { orderChanges, orderOf, sortByOrder, withOrderField } from "./mapOrder";

const note = { id: "n", name: "note", type: "text", textValue: "x" } as EntityFieldData;

describe("orderOf and sortByOrder", () => {
  test("reads the field, or 0 without one", () => {
    expect([orderOf({ fields: withOrderField([note], 3) }), orderOf({ fields: [note] })]).toEqual([3, 0]);
  });

  test("sorts by order, then by name", () => {
    const rows = [
      { name: "B", order: 0 },
      { name: "A", order: 1 },
      { name: "C", order: 0 },
    ];
    expect(sortByOrder(rows).map(r => r.name)).toEqual(["B", "C", "A"]);
  });
});

describe("withOrderField", () => {
  test("gives a new field an id HomeBox accepts, not an empty string", () => {
    expect(withOrderField([note], 2).find(f => f.name === "layout_order")?.id).toMatch(/^[0-9a-f-]{36}$/);
  });

  test("adds the field and keeps the others", () => {
    expect(withOrderField([note], 2).map(f => f.name)).toEqual(["note", "layout_order"]);
  });

  test("changes the field it already has, keeping its id", () => {
    const first = withOrderField([{ ...note }], 1).map(f => (f.name === "layout_order" ? { ...f, id: "x1" } : f));
    const again = withOrderField(first, 5).find(f => f.name === "layout_order");
    expect([again?.numberValue, again?.textValue, again?.id]).toEqual([5, "5", "x1"]);
  });
});

describe("orderChanges", () => {
  test("lists only what is not already in its place", () => {
    expect(orderChanges(["a", "b", "c"], { a: 0, b: 2, c: 1 })).toEqual([
      { id: "b", order: 1 },
      { id: "c", order: 2 },
    ]);
  });

  test("writes all of them when none has an order yet", () => {
    expect(orderChanges(["a", "b"], {})).toEqual([
      { id: "a", order: 0 },
      { id: "b", order: 1 },
    ]);
  });
});
