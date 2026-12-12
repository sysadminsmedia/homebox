import { describe, expect, test } from "vitest";
import { layoutFor, rackFor } from "./focus";

describe("rackFor", () => {
  test("is the nearest ancestor that is a rack", () => {
    expect(rackFor(["room", "rack", "shelf", "bin"], ["rack", "room"])).toBe("rack");
  });

  test("is the entity itself when it is a rack", () => {
    expect(rackFor(["room", "rack"], ["rack"])).toBe("rack");
  });

  test("is null when nothing on the path is a rack", () => {
    expect(rackFor(["room", "shelf"], ["rack"])).toBeNull();
  });
});

describe("layoutFor", () => {
  const layouts = [
    { id: "a", rackIds: ["r1"] },
    { id: "b", rackIds: ["r2", "r3"] },
  ];

  test("finds the layout whose rack holds the entity", () => {
    expect(layoutFor(["b", "r3", "bin"], layouts)).toEqual({ layoutId: "b", rackId: "r3" });
  });

  test("is null for an entity on no layout", () => {
    expect(layoutFor(["x", "y"], layouts)).toBeNull();
  });
});
