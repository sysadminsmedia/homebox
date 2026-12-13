import { describe, expect, test } from "vitest";
import type { EntityFieldData } from "~~/lib/api/types/data-contracts";
import {
  changedRacks,
  clampMapSize,
  moveRack,
  newRack,
  normalizeTurn,
  rackReach,
  removedRacks,
  resizeRack,
  toBoxFrame,
  turnRack,
  turnRackByPointer,
  unplacedChildren,
  withBoxFields,
  withoutBoxFields,
  withoutSizeFields,
  withSizeFields,
} from "./mapEdit";
import type { MapRack } from "./mapPlan";

const rack: MapRack = { id: "a", name: "Rack A", box: { x: 100, y: 50, w: 70, h: 200, rotate: 0 } };
const size = { width: 900, height: 560 };

describe("moveRack", () => {
  test("moves by the distance in whole units", () => {
    expect(moveRack(rack, 10.4, -5.6, size).box).toMatchObject({ x: 110, y: 44, w: 70, h: 200 });
  });

  test("keeps the box inside the map", () => {
    expect(moveRack(rack, -500, -500, size).box).toMatchObject({ x: 0, y: 0 });
    expect(moveRack(rack, 5000, 5000, size).box).toMatchObject({ x: 830, y: 360 });
  });
});

describe("changedRacks", () => {
  test("lists only moved racks", () => {
    const other = { ...rack, id: "b" };
    expect(changedRacks([rack, other], [moveRack(rack, 20, 0, size), other]).map(r => r.id)).toEqual(["a"]);
  });

  test("lists nothing when nothing changed", () => {
    expect(changedRacks([rack], [{ ...rack }])).toEqual([]);
  });
});

describe("withBoxFields", () => {
  const field = (name: string, numberValue: number, textValue = String(numberValue)): EntityFieldData => ({
    booleanValue: false,
    id: name + "-id",
    name,
    numberValue,
    textValue,
    type: "number",
  });

  test("leaves a text field named like an inherited property alone", () => {
    const own: EntityFieldData = { ...field("constructor", 0, "keep me"), type: "text" };
    const out = withBoxFields([own], rack.box);
    expect(out.find(f => f.name === "constructor")).toEqual(own);
  });

  test("updates the number and its text copy and keeps the field id", () => {
    const out = withBoxFields(
      [field("layout_x", 1), field("layout_y", 2), field("layout_w", 3), field("layout_h", 4)],
      rack.box
    );
    expect(out.find(f => f.name === "layout_x")).toMatchObject({
      id: "layout_x-id",
      numberValue: 100,
      textValue: "100",
    });
  });

  test("leaves other fields alone and adds missing box fields", () => {
    const note: EntityFieldData = {
      booleanValue: false,
      id: "n",
      name: "Colour",
      numberValue: 0,
      textValue: "red",
      type: "text",
    };
    const out = withBoxFields([note], rack.box);
    expect(out[0]).toBe(note);
    expect(out.map(f => f.name)).toEqual(["Colour", "layout_x", "layout_y", "layout_w", "layout_h"]);
  });

  test("writes a turn only when there is one or a turn field already exists", () => {
    expect(withBoxFields([], rack.box).some(f => f.name === "layout_rotate")).toBe(false);
    expect(withBoxFields([], { ...rack.box, rotate: 20 }).find(f => f.name === "layout_rotate")?.numberValue).toBe(20);
    expect(
      withBoxFields([field("layout_rotate", 20)], rack.box).find(f => f.name === "layout_rotate")?.numberValue
    ).toBe(0);
  });
});

describe("normalizeTurn", () => {
  test("keeps the -179 to 180 range", () => {
    expect([
      normalizeTurn(270),
      normalizeTurn(-180),
      normalizeTurn(540),
      normalizeTurn(180),
      normalizeTurn(-90),
    ]).toEqual([-90, 180, 180, 180, -90]);
  });
});

describe("turnRack", () => {
  test("sets an angle", () => {
    expect(turnRack(rack, 45).box.rotate).toBe(45);
  });

  test("turns by a step and wraps", () => {
    expect(turnRack({ ...rack, box: { ...rack.box, rotate: 120 } }, 90, true).box.rotate).toBe(-150);
  });
});

describe("toBoxFrame", () => {
  test("a turned box sees a downward move as a sideways one", () => {
    const m = toBoxFrame(0, 10, 90);
    expect(m.dx).toBeCloseTo(10);
    expect(m.dy).toBeCloseTo(0);
  });
});

describe("resizeRack", () => {
  test("grows from the bottom right corner", () => {
    expect(resizeRack(rack, 30, 20, size).box).toMatchObject({ x: 100, y: 50, w: 100, h: 220 });
  });

  test("never gets smaller than the minimum side", () => {
    expect(resizeRack(rack, -500, -500, size).box).toMatchObject({ w: 10, h: 10 });
  });

  test("stops at the edge of the map", () => {
    expect(resizeRack(rack, 5000, 5000, size).box).toMatchObject({ w: 800, h: 510 });
  });

  test("follows the turned sides of a turned box", () => {
    expect(resizeRack({ ...rack, box: { ...rack.box, rotate: 90 } }, 0, 10, size).box).toMatchObject({ w: 80, h: 200 });
  });
});

describe("withoutBoxFields", () => {
  test("drops the box and turn fields and keeps the rest", () => {
    const f = (name: string): EntityFieldData => ({
      booleanValue: false,
      id: name,
      name,
      numberValue: 1,
      textValue: "1",
      type: "number",
    });
    expect(
      withoutBoxFields([
        f("layout_x"),
        f("layout_y"),
        f("layout_w"),
        f("layout_h"),
        f("layout_rotate"),
        f("Colour"),
      ]).map(x => x.name)
    ).toEqual(["Colour"]);
  });
});

describe("withSizeFields", () => {
  test("writes the size and keeps other fields", () => {
    const note: EntityFieldData = {
      booleanValue: false,
      id: "n",
      name: "Note",
      numberValue: 0,
      textValue: "x",
      type: "text",
    };
    const out = withSizeFields([note], { width: 900, height: 560 });
    expect(out[0]).toBe(note);
    expect(out.slice(1).map(f => [f.name, f.numberValue, f.textValue])).toEqual([
      ["layout_width", 900, "900"],
      ["layout_height", 560, "560"],
    ]);
  });
});

describe("clampMapSize", () => {
  test("rounds and keeps the range", () => {
    expect([clampMapSize(12.6), clampMapSize(5), clampMapSize(99999)]).toEqual([100, 100, 10000]);
  });

  test("does not go under the floor it is given", () => {
    expect([clampMapSize(500, 880), clampMapSize(500, 120.2), clampMapSize(1200, 880)]).toEqual([880, 500, 1200]);
  });

  test("the floor wins over the upper limit, so a layout already bigger than it is not cut under its racks", () => {
    expect([clampMapSize(13000, 12000), clampMapSize(99999, 12000), clampMapSize(500, 12000)]).toEqual([
      12000, 12000, 12000,
    ]);
    expect(clampMapSize(99999, 500)).toBe(10000);
  });
});

describe("rackReach", () => {
  test("is how far right and down the racks go, and zero with none", () => {
    expect(rackReach([rack, { ...rack, id: "b", box: { ...rack.box, x: 800, w: 80 } }])).toEqual({
      width: 880,
      height: 250,
    });
    expect(rackReach([])).toEqual({ width: 0, height: 0 });
  });

  test("counts a turned rack by the edges it is drawn with", () => {
    const turned = (rotate: number) => ({ ...rack, box: { x: 100, y: 100, w: 80, h: 200, rotate } });
    // Turned a quarter, 80 by 200 about its middle (140, 200) becomes 200 wide and 80 tall.
    expect(rackReach([turned(90)])).toEqual({ width: 240, height: 240 });
    expect(rackReach([turned(0)])).toEqual({ width: 180, height: 300 });
    expect(rackReach([turned(180)])).toEqual({ width: 180, height: 300 });
    expect(rackReach([turned(45)]).width).toBeGreaterThan(180);
  });
});

describe("removedRacks", () => {
  test("lists saved racks missing from the draft", () => {
    expect(removedRacks([rack, { ...rack, id: "b" }], [{ ...rack, id: "b" }])).toEqual(["a"]);
  });

  test("ignores racks that were only added in the draft", () => {
    expect(removedRacks([], [rack])).toEqual([]);
  });
});

describe("unplacedChildren", () => {
  const tree = [
    {
      id: "root",
      name: "Root",
      type: "location",
      children: [
        {
          id: "a",
          name: "Rack A",
          type: "location",
          children: [{ id: "s", name: "Shelf", type: "location", children: [] }],
        },
        { id: "b", name: "Rack B", type: "location", children: [] },
      ],
    },
  ];

  test("lists the direct children that are not placed", () => {
    expect(unplacedChildren(tree, "root", ["a"]).map(c => c.id)).toEqual(["b"]);
  });

  test("lists nothing for a root that is not in the tree", () => {
    expect(unplacedChildren(tree, "missing", [])).toEqual([]);
  });
});

describe("newRack", () => {
  test("starts near the top left and fits a small map", () => {
    expect(newRack({ id: "n", name: "N" }, size).box).toMatchObject({ x: 20, y: 20, w: 80, h: 40, rotate: 0 });
    expect(newRack({ id: "n", name: "N" }, { width: 50, height: 30 }).box).toMatchObject({ x: 0, y: 0, w: 50, h: 30 });
  });
});

describe("turnRackByPointer", () => {
  const box: MapRack = { id: "a", name: "A", box: { x: 0, y: 0, w: 100, h: 100, rotate: 0 } };

  test("follows the pointer about the middle", () => {
    expect(turnRackByPointer(box, { x: 100, y: 50 }, { x: 50, y: 100 }).box.rotate).toBe(90);
  });

  test("adds to the turn the rack already had", () => {
    const turned = { ...box, box: { ...box.box, rotate: 30 } };
    expect(turnRackByPointer(turned, { x: 100, y: 50 }, { x: 50, y: 100 }).box.rotate).toBe(120);
  });

  test("keeps to 15 degree steps with Shift", () => {
    expect(turnRackByPointer(box, { x: 100, y: 50 }, { x: 100, y: 62 }, true).box.rotate % 15).toBe(0);
  });
});

describe("withoutSizeFields", () => {
  test("drops the size and keeps other fields", () => {
    const note: EntityFieldData = { name: "note", type: "text", textValue: "x" } as EntityFieldData;
    const out = withoutSizeFields(withSizeFields([note], size));
    expect(out.map(f => f.name)).toEqual(["note"]);
  });
});
