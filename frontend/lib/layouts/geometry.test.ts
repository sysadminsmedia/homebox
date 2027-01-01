import { describe, expect, test } from "vitest";
import { labelSize, turnTransform } from "./geometry";

describe("turnTransform", () => {
  test("turns about the middle", () => {
    expect(turnTransform({ x: 10, y: 20, w: 100, h: 50, rotate: 90 })).toBe("rotate(90 60 45)");
  });

  test("is empty when not turned", () => {
    expect(turnTransform({ x: 0, y: 0, w: 1, h: 1, rotate: 0 })).toBe("");
  });
});

describe("labelSize", () => {
  test("is a third of the smaller side", () => {
    expect(labelSize({ w: 300, h: 90 })).toBe(30);
  });

  test("never goes below 8", () => {
    expect(labelSize({ w: 6, h: 6 })).toBe(8);
  });
});
