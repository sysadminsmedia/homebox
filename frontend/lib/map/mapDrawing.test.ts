import { describe, expect, test } from "vitest";
import { isOurs, replacedBy, sourceSvgOf } from "./mapDrawing";

describe("sourceSvgOf", () => {
  const att = (id: string, title: string, createdAt: string, primary = false) =>
    ({ id, title, createdAt, primary }) as unknown as import("~~/lib/api/types/data-contracts").ItemAttachment;

  test("is the newest svg the editor wrote", () => {
    const list = [
      att("1", "layout-100.svg", "2026-01-01T00:00:00Z"),
      att("2", "layout-200.svg", "2026-02-01T00:00:00Z"),
      att("3", "layout-300.png", "2026-03-01T00:00:00Z"),
      att("4", "floor-plan.svg", "2026-04-01T00:00:00Z"),
    ];
    expect(sourceSvgOf(list)?.id).toBe("2");
  });

  test("is the svg written with the primary photo, even when another save's svg is newer", () => {
    const list = [
      att("a-svg", "layout-100.svg", "2026-01-01T00:00:00Z"),
      att("b-svg", "layout-200.svg", "2026-01-01T00:00:01Z"),
      att("b-png", "layout-200.png", "2026-01-01T00:00:02Z", true),
      att("a-png", "layout-100.png", "2026-01-01T00:00:03Z"),
    ];
    expect(sourceSvgOf(list)?.id).toBe("b-svg");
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

  test("takes only files the editor named, never a picture that merely shares a title", () => {
    const list = [
      att("svg", "layout-100.svg", false),
      att("png", "layout-100.png", true),
      att("plan", "Floor plan", true),
      att("source", "Floor plan (SVG source)", false),
      att("other", "front.jpg", true),
    ];
    expect(replacedBy(list).map(a => a.id)).toEqual(["svg", "png"]);
  });

  test("leaves a svg whose png is not there yet, which another window may be saving", () => {
    const list = [
      att("old-svg", "layout-100.svg", false),
      att("old-png", "layout-100.png", true),
      att("new-svg", "layout-200.svg", false),
    ];
    expect(replacedBy(list).map(a => a.id)).toEqual(["old-svg", "old-png"]);
  });
});
