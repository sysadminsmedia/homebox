// The floor plan drawing: its SVG written and read back, a picture drawn elsewhere, and the edits the editor makes.
import { describe, expect, it } from "vitest";
import * as D from "./floorplan";
import { FURNITURE, furnitureSvg, type Furniture } from "./furniture";

// Runs every check so one run reports every failure.
// Reading a drawing needs a DOMParser, which the plain node test run does not have; these run where one exists.
const noDom = typeof DOMParser === "undefined";
const multiAssert = (checks: [string, () => void][]) => checks.forEach(([, check]) => check());

const start = (): D.Drawing => ({
  width: 400,
  height: 200,
  next: 5,
  shapes: [
    { kind: "wall", id: "s1", x1: 0, y1: 0, x2: 400, y2: 0, dashed: false },
    { kind: "box", id: "s2", x: 10, y: 20, w: 60, h: 30, rotate: 30, style: "bench" },
    { kind: "label", id: "s3", x: 200, y: 100, text: "Shop <1>", small: true, rotate: -90 },
    {
      kind: "picture",
      id: "s4",
      x: 5,
      y: 5,
      w: 20,
      h: 10,
      rotate: 0,
      href: "data:image/png;base64,AAAA",
    },
  ],
});

describe("the floor plan drawing", () => {
  it.skipIf(noDom)("reads back every shape it wrote, and keeps what it did not draw", () => {
    const d = start();
    const svg = D.drawingSvg(d);
    const withOther = svg.replace("</svg>", '<circle cx="5" cy="5" r="3"/></svg>');
    const back = D.parseDrawing(withOther, 400, 200);
    multiAssert([
      ["shapes", () => expect(back.shapes.slice(0, 4)).toEqual(d.shapes)],
      ["other kept", () => expect(back.shapes[4]).toMatchObject({ kind: "other" })],
      ["other written back", () => expect(D.drawingSvg(back)).toContain("<circle")],
      ["next id", () => expect(back.next).toBe(6)],
    ]);
  });

  it.skipIf(noDom)("takes an SVG drawn elsewhere as one picture, with its proportions, centred", () => {
    const d = D.parseDrawing('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><rect/></svg>', 400, 200);
    const p = d.shapes[0] as D.Picture;
    multiAssert([
      ["one picture", () => expect(d.shapes.map(s => s.kind)).toEqual(["picture"])],
      ["square, as tall as the map, centred", () => expect([p.x, p.y, p.w, p.h]).toEqual([100, 0, 200, 200])],
      ["the file inside it", () => expect(p.href.startsWith("data:image/svg+xml;base64,")).toBe(true)],
      ["not an SVG", () => expect(() => D.parseDrawing("<html/>", 400, 200)).toThrow(/not an SVG/)],
    ]);
  });

  it("adds shapes in the middle, changes them within limits, and reorders and deletes them", () => {
    const { drawing: a, id } = D.addShape(start(), "dashed");
    const b = D.changeShape(a, "s2", { w: 1, rotate: 200 });
    const c = D.reorder(b, "s1", "front");
    const e = D.removeShape(c, "s3");
    multiAssert([
      ["new id", () => expect(id).toBe("s5")],
      [
        "dashed wall across the middle",
        () =>
          expect(a.shapes[a.shapes.length - 1]).toMatchObject({
            kind: "wall",
            dashed: true,
            y1: 100,
            y2: 100,
          }),
      ],
      ["size kept to the least", () => expect((b.shapes[1] as D.Box).w).toBe(D.MIN_SIZE)],
      ["angle wrapped", () => expect((b.shapes[1] as D.Box).rotate).toBe(-160)],
      ["no change is the same drawing", () => expect(D.changeShape(a, "s2", { w: 60 })).toBe(a)],
      ["to the front", () => expect(c.shapes[c.shapes.length - 1]?.id).toBe("s1")],
      [
        "changes listed",
        () => expect(D.drawingChanges(start(), e)).toEqual(["1 shape added", "1 shape changed", "1 shape deleted"]),
      ],
      [
        "order only",
        () =>
          expect(D.drawingChanges(start(), D.reorder(start(), "s4", "back"))).toEqual(["Shapes put in a new order"]),
      ],
    ]);
  });

  it("resizes a turned box by its far corner, keeping the opposite corner in place", () => {
    const box: D.Box = {
      kind: "box",
      id: "b",
      x: 0,
      y: 0,
      w: 100,
      h: 50,
      rotate: 90,
      style: "room",
    };
    // Turned a quarter clockwise, the box's own width runs down the map: dragging 20 down widens it by 20.
    const r = D.resized(box, 0, 20);
    const corner = (b: { x: number; y: number; w: number; h: number }, a: number) => {
      const t = (a * Math.PI) / 180;
      const cx = b.x + b.w / 2;
      const cy = b.y + b.h / 2;
      return [
        cx - (b.w / 2) * Math.cos(t) + (b.h / 2) * Math.sin(t),
        cy - (b.w / 2) * Math.sin(t) - (b.h / 2) * Math.cos(t),
      ].map(n => Math.round(n * 1000) / 1000);
    };
    multiAssert([
      ["wider", () => expect(Math.round(r.w!)).toBe(120)],
      ["as tall", () => expect(Math.round(r.h!)).toBe(50)],
      ["corner stays", () => expect(corner({ ...box, ...r } as D.Box, 90)).toEqual(corner(box, 90))],
    ]);
  });

  it.skipIf(noDom)("reads back furniture, round boxes and outlines, open and closed", () => {
    const d: D.Drawing = {
      width: 400,
      height: 200,
      next: 5,
      shapes: [
        { kind: "item", id: "s1", x: 10, y: 20, w: 88, h: 36, rotate: 45, piece: "sofa" },
        { kind: "box", id: "s2", x: 50, y: 50, w: 30, h: 20, rotate: 10, style: "round" },
        {
          kind: "outline",
          id: "s3",
          points: [
            [0, 0],
            [100, 0],
            [100, 50],
          ],
          closed: true,
          style: "bench",
        },
        {
          kind: "outline",
          id: "s4",
          points: [
            [5, 5],
            [60.5, 5],
          ],
          closed: false,
          style: "wall",
        },
      ],
    };
    const svg = D.drawingSvg(d);
    multiAssert([
      ["shapes", () => expect(D.parseDrawing(svg, 400, 200).shapes).toEqual(d.shapes)],
      ["round drawn as an ellipse", () => expect(svg).toContain('<ellipse data-shape="box"')],
      ["furniture drawn in place", () => expect(svg).toContain("translate(10 20) rotate(45 44 18)")],
      ["open outline as a line", () => expect(svg).toContain('<polyline data-shape="outline"')],
      ["names", () => expect(d.shapes.map(D.shapeName)).toEqual(["Sofa", "Round", "Outline", "Bent wall"])],
    ]);
  });

  it("adds furniture at its size for the map, and gives an outline corners and takes them away", () => {
    const { drawing, id } = D.addFurniture(start(), "bed");
    const bed = drawing.shapes.find(s => s.id === id)!;
    const { drawing: withL, id: lid } = D.addShape(drawing, "outline");
    const corners = (d: D.Drawing) => {
      const s = d.shapes.find(x => x.id === lid)!;
      return s.kind === "outline" ? s.points : [];
    };
    const seven = D.addCorner(withL, lid);
    let three = withL;
    for (let i = 0; i < 6; i++) three = D.removeCorner(three, lid);
    const moved = D.changeShape(withL, lid, D.moved(withL.shapes[withL.shapes.length - 1]!, 1.04, 2));
    multiAssert([
      // A tenth of the map's shorter side is 20.
      ["bed size", () => expect(bed).toMatchObject({ kind: "item", w: 30, h: 40, x: 185, y: 80 })],
      ["an L", () => expect(corners(withL)).toHaveLength(6)],
      ["corner in the longest side", () => expect(corners(seven)[1]).toEqual([200, 80])],
      ["at least three", () => expect(corners(three)).toHaveLength(3)],
      ["moved, rounded", () => expect(corners(moved)[0]).toEqual([161, 82])],
    ]);
  });

  it.skipIf(noDom)("draws every piece of furniture as well-formed SVG at any size", () => {
    const parser = new DOMParser();
    const bad = (Object.keys(FURNITURE) as Furniture[]).filter(k => {
      const svg = `<svg xmlns="http://www.w3.org/2000/svg">${furnitureSvg(k, 37, 23)}</svg>`;
      const doc = parser.parseFromString(svg, "image/svg+xml");
      return !!doc.querySelector("parsererror") || svg.includes("NaN") || !doc.documentElement.children.length;
    });
    expect(bad).toEqual([]);
  });
});
