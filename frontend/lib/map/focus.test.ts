import { describe, expect, test } from "vitest";
import { layoutRackOf } from "./focus";

describe("layoutRackOf", () => {
  test("is the top two places on the path", () => {
    expect(layoutRackOf(["room", "rack", "shelf", "bin"])).toEqual({ layoutId: "room", rackId: "rack" });
  });

  test("is the layout's rack when the entity is the rack itself", () => {
    expect(layoutRackOf(["room", "rack"])).toEqual({ layoutId: "room", rackId: "rack" });
  });

  test("is null for a top-level location or no path", () => {
    expect([layoutRackOf(["room"]), layoutRackOf([])]).toEqual([null, null]);
  });
});
