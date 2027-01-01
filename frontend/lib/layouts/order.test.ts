import { describe, expect, test } from "vitest";
import { moveBy, moveTo } from "./order";

describe("moveTo", () => {
  test("moves an entry forward and back, keeping the rest in order", () => {
    expect([moveTo(["a", "b", "c", "d"], 0, 2), moveTo(["a", "b", "c", "d"], 3, 1)]).toEqual([
      ["b", "c", "a", "d"],
      ["a", "d", "b", "c"],
    ]);
  });

  test("changes nothing for the same place or one out of range", () => {
    const list = ["a", "b"];
    expect([moveTo(list, 1, 1), moveTo(list, -1, 0), moveTo(list, 0, 5)]).toEqual([list, list, list]);
  });
});

describe("moveBy", () => {
  test("moves one place up or down", () => {
    expect([moveBy(["a", "b", "c"], "b", -1), moveBy(["a", "b", "c"], "b", 1)]).toEqual([
      ["b", "a", "c"],
      ["a", "c", "b"],
    ]);
  });

  test("stops at the ends and ignores a stranger", () => {
    const list = ["a", "b"];
    expect([moveBy(list, "a", -1), moveBy(list, "b", 1), moveBy(list, "z", 1)]).toEqual([list, list, list]);
  });
});
