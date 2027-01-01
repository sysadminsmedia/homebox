import { describe, expect, test } from "vitest";
import { madeByEditor, newDrawingTitle } from "./drawings";

describe("madeByEditor", () => {
  test("is true for a name the editor generated", () => {
    expect(madeByEditor({ title: newDrawingTitle(1766000000000, 0.123456789), type: "attachment" })).toBe(true);
  });

  test("is false for a file someone attached", () => {
    expect(madeByEditor({ title: "plan.svg", type: "attachment" })).toBe(false);
    expect(madeByEditor({ title: "floor-plan.svg", type: "attachment" })).toBe(false);
    expect(madeByEditor({ title: "floor-plan-original.svg", type: "attachment" })).toBe(false);
  });

  test("is false for another attachment type, or when the file is not found", () => {
    expect(madeByEditor({ title: newDrawingTitle(), type: "photo" })).toBe(false);
    expect(madeByEditor(undefined)).toBe(false);
  });
});

describe("newDrawingTitle", () => {
  test("always has a suffix, even for a random number that gives a short one", () => {
    expect(newDrawingTitle(1766000000000, 0.5)).toMatch(/^floor-plan-1766000000000-[a-z0-9]{6}\.svg$/);
    expect(newDrawingTitle(1766000000000, 0)).toMatch(/^floor-plan-1766000000000-[a-z0-9]{6}\.svg$/);
  });
});
