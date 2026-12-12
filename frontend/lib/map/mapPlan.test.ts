import { describe, expect, test } from "vitest";
import type { EntityOut, ItemAttachment } from "~~/lib/api/types/data-contracts";
import { backdropOf, planOf } from "./mapPlan";

const num = (name: string, numberValue: number) => ({ name, type: "number", numberValue, textValue: "" });
const att = (id: string, over: Partial<ItemAttachment> = {}) =>
  ({ id, type: "photo", mimeType: "image/png", primary: false, ...over }) as ItemAttachment;
const loc = (id: string, name: string, fields: ReturnType<typeof num>[], attachments: ItemAttachment[] = []) =>
  ({ id, name, fields, attachments }) as unknown as EntityOut;

describe("backdropOf", () => {
  test("prefers the primary photo", () => {
    expect(backdropOf([att("a"), att("b", { primary: true })])).toBe("b");
  });

  test("falls back to the first photo", () => {
    expect(backdropOf([att("a"), att("b")])).toBe("a");
  });

  test("ignores an SVG source and other attachment types", () => {
    expect(
      backdropOf([
        att("svg", { type: "attachment", mimeType: "image/svg+xml" }),
        att("doc", { mimeType: "application/pdf" }),
      ])
    ).toBeNull();
  });

  test("is null with no attachments", () => {
    expect(backdropOf(undefined)).toBeNull();
  });
});

describe("planOf", () => {
  const size = [num("layout_width", 800), num("layout_height", 500)];
  const box = (x: number) => [num("layout_x", x), num("layout_y", 0), num("layout_w", 10), num("layout_h", 10)];

  test("a location with no size is not a map", () => {
    expect(planOf(loc("m", "Room", []), [])).toBeNull();
  });

  test("keeps the racks that have a box and drops the rest", () => {
    const plan = planOf(loc("m", "Room", size, [att("bg", { primary: true })]), [
      loc("r1", "Rack A", box(5)),
      loc("r2", "Loose shelf", []),
    ]);
    expect(plan).toEqual({
      id: "m",
      name: "Room",
      size: { width: 800, height: 500 },
      backdrop: "bg",
      racks: [{ id: "r1", name: "Rack A", box: { x: 5, y: 0, w: 10, h: 10, rotate: 0 } }],
    });
  });
});
