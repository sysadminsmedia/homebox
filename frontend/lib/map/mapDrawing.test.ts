import { describe, expect, test } from "vitest";
import { isOurs, replacedBy, sourceSvgOf } from "./mapDrawing";

describe("sourceSvgOf", () => {
  const att = (id: string, title: string, createdAt: string) =>
    ({ id, title, createdAt }) as unknown as import("~~/lib/api/types/data-contracts").ItemAttachment;

  test("is the newest svg the editor wrote", () => {
    const list = [
      att("1", "layout-100.svg", "2026-01-01T00:00:00Z"),
      att("2", "layout-200.svg", "2026-02-01T00:00:00Z"),
      att("3", "layout-300.png", "2026-03-01T00:00:00Z"),
      att("4", "floor-plan.svg", "2026-04-01T00:00:00Z"),
    ];
    expect(sourceSvgOf(list)?.id).toBe("2");
  });

  test("takes the companion app's source file too", () => {
    expect(sourceSvgOf([att("5", "Floor plan (SVG source)", "2026-05-01T00:00:00Z")])?.id).toBe("5");
  });

  test("is null when the editor wrote none", () => {
    expect(sourceSvgOf([att("4", "floor-plan.svg", "2026-04-01T00:00:00Z")])).toBeNull();
    expect(sourceSvgOf(null)).toBeNull();
  });

  test("tells our files from other pictures", () => {
    expect([
      isOurs({ title: "layout-123.png" }),
      isOurs({ title: "Floor plan" }),
      isOurs({ title: "photo.png" }),
    ]).toEqual([true, true, false]);
  });
});

describe("replacedBy", () => {
  const att = (id: string, title: string, primary: boolean) =>
    ({
      id,
      title,
      primary,
      createdAt: "2026-01-01T00:00:00Z",
    }) as unknown as import("~~/lib/api/types/data-contracts").ItemAttachment;

  test("keeps a picture someone attached that only shares a title", () => {
    const list = [
      att("svg", "layout-100.svg", false),
      att("png", "layout-100.png", true),
      att("mine", "Floor plan", false),
      att("other", "front.jpg", true),
    ];
    expect(replacedBy(list).map(a => a.id)).toEqual(["svg", "png"]);
  });
});
