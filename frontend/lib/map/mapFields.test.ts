import { describe, expect, test } from "vitest";
import { fieldNumber, mapSizeOf, rackBoxOf, turnTransform } from "./mapFields";

const num = (name: string, numberValue: number, textValue = "") => ({ name, type: "number", numberValue, textValue });
const txt = (name: string, textValue: string) => ({ name, type: "text", numberValue: 0, textValue });

describe("fieldNumber", () => {
  test("reads a number field", () => {
    expect(fieldNumber({ fields: [num("a", 5)] }, "a")).toBe(5);
  });

  test("reads the text copy when the number is zero", () => {
    expect(fieldNumber({ fields: [num("a", 0, "12.5")] }, "a")).toBe(12.5);
  });

  test("reads a fraction kept as text beside its whole number, as the editors write it", () => {
    expect(fieldNumber({ fields: [num("a", 13, "13.5")] }, "a")).toBe(13.5);
    // Text that is a different number than the stored one does not override it.
    expect(fieldNumber({ fields: [num("a", 13, "20")] }, "a")).toBe(13);
    expect(fieldNumber({ fields: [num("a", 13, "big")] }, "a")).toBe(13);
  });

  test("reads a text field that holds a number", () => {
    expect(fieldNumber({ fields: [txt("a", " 7 ")] }, "a")).toBe(7);
  });

  test("a zero number with no text is zero", () => {
    expect(fieldNumber({ fields: [num("a", 0)] }, "a")).toBe(0);
  });

  test("is null for a missing field, no fields, or text that is not a number", () => {
    expect(fieldNumber({ fields: [] }, "a")).toBeNull();
    expect(fieldNumber({}, "a")).toBeNull();
    expect(fieldNumber({ fields: [txt("a", "big")] }, "a")).toBeNull();
  });
});

describe("mapSizeOf", () => {
  test("needs a positive width and height", () => {
    expect(mapSizeOf({ fields: [num("layout_width", 800), num("layout_height", 500)] })).toEqual({
      width: 800,
      height: 500,
    });
    expect(mapSizeOf({ fields: [num("layout_width", 800)] })).toBeNull();
    expect(mapSizeOf({ fields: [num("layout_width", 0, "0"), num("layout_height", 500)] })).toBeNull();
  });
});

describe("rackBoxOf", () => {
  const box = [num("layout_x", 10), num("layout_y", 20), num("layout_w", 100), num("layout_h", 50)];

  test("reads the box, with no turn as 0", () => {
    expect(rackBoxOf({ fields: box })).toEqual({ x: 10, y: 20, w: 100, h: 50, rotate: 0 });
  });

  test("reads the turn", () => {
    expect(rackBoxOf({ fields: [...box, num("layout_rotate", -30)] })?.rotate).toBe(-30);
  });

  test("a box at the origin is still a box", () => {
    const fields = [num("layout_x", 0, "0"), num("layout_y", 0, "0"), num("layout_w", 5), num("layout_h", 5)];
    expect(rackBoxOf({ fields })).toEqual({ x: 0, y: 0, w: 5, h: 5, rotate: 0 });
  });

  test("is null without a size", () => {
    expect(rackBoxOf({ fields: [num("layout_x", 1), num("layout_y", 1)] })).toBeNull();
  });
});

describe("turnTransform", () => {
  test("turns about the middle", () => {
    expect(turnTransform({ x: 10, y: 20, w: 100, h: 50, rotate: 90 })).toBe("rotate(90 60 45)");
  });

  test("is empty when not turned", () => {
    expect(turnTransform({ x: 0, y: 0, w: 1, h: 1, rotate: 0 })).toBe("");
  });
});
