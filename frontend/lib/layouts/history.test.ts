import { describe, expect, test } from "vitest";
import { EditHistory } from "./history";

describe("EditHistory", () => {
  test("starts at the start and cannot undo", () => {
    const h = new EditHistory({ n: 0 });
    expect([h.current, h.start, h.canUndo]).toEqual([h.start, h.start, false]);
  });

  test("undo goes back one change at a time", () => {
    const a = { n: 1 };
    const b = { n: 2 };
    const h = new EditHistory({ n: 0 });
    h.push(a);
    h.push(b);
    expect(h.undo()).toBe(a);
    expect(h.undo().n).toBe(0);
    expect(h.canUndo).toBe(false);
  });

  test("pushing the same step twice is one step", () => {
    const a = { n: 1 };
    const h = new EditHistory({ n: 0 });
    h.push(a);
    h.push(a);
    expect(h.undo().n).toBe(0);
  });

  test("replace swaps the latest step, so a drag is one undo", () => {
    const h = new EditHistory({ n: 0 });
    h.replace({ n: 1 });
    h.replace({ n: 2 });
    expect(h.current.n).toBe(2);
    expect(h.undo().n).toBe(0);
  });
});
