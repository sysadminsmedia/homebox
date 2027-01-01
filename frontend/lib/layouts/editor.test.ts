import { describe, expect, test } from "vitest";
import type { LayoutPlacement } from "~~/lib/api/types/data-contracts";
import {
  changedPlacements,
  clampLayoutSize,
  moveBox,
  newPlacement,
  normalizeTurn,
  removedIds,
  resizeBox,
  toBoxFrame,
  turnBox,
  turnByPointer,
  unplacedBelow,
} from "./editor";

const rack: LayoutPlacement = { entityId: "a", name: "Rack A", x: 100, y: 50, w: 70, h: 200, rotate: 0 };
const size = { width: 900, height: 560 };

describe("moveBox", () => {
  test("moves by the distance in whole units", () => {
    expect(moveBox(rack, 10.4, -5.6, size)).toMatchObject({ x: 110, y: 44 });
  });

  test("keeps the box inside the layout", () => {
    expect(moveBox(rack, -500, -500, size)).toMatchObject({ x: 0, y: 0 });
    expect(moveBox(rack, 5000, 5000, size)).toMatchObject({ x: 830, y: 360 });
  });

  test("leaves a box bigger than the layout at the corner", () => {
    expect(moveBox({ ...rack, w: 1000 }, 50, 0, size).x).toBe(0);
  });
});

describe("changedPlacements", () => {
  test("lists only moved placements", () => {
    const other = { ...rack, entityId: "b", name: "Rack B" };
    const out = changedPlacements([rack, other], [moveBox(rack, 20, 0, size), other]);
    expect(out).toEqual([{ entityId: "a", x: 120, y: 50, w: 70, h: 200, rotate: 0, pictureId: null }]);
  });

  test("lists nothing when nothing changed", () => {
    expect(changedPlacements([rack], [{ ...rack }])).toEqual([]);
  });

  test("keeps the picture of a changed placement", () => {
    const out = changedPlacements([rack], [{ ...rack, x: 1, pictureId: "pic" }]);
    expect(out[0]?.pictureId).toBe("pic");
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

describe("turnBox", () => {
  test("sets an angle", () => {
    expect(turnBox(rack, 45).rotate).toBe(45);
  });

  test("turns by a step and wraps", () => {
    expect(turnBox({ ...rack, rotate: 120 }, 90, true).rotate).toBe(-150);
  });
});

describe("toBoxFrame", () => {
  test("is the same movement when not turned", () => {
    const m = toBoxFrame(10, 5, 0);
    expect([m.dx, m.dy]).toEqual([10, 5]);
  });

  test("a turned box sees a downward move as a sideways one", () => {
    const m = toBoxFrame(0, 10, 90);
    expect(m.dx).toBeCloseTo(10);
    expect(m.dy).toBeCloseTo(0);
  });
});

describe("resizeBox", () => {
  test("grows from the bottom right corner", () => {
    expect(resizeBox(rack, 30, 20, size)).toMatchObject({ x: 100, y: 50, w: 100, h: 220 });
  });

  test("never gets smaller than the minimum side", () => {
    expect(resizeBox(rack, -500, -500, size)).toMatchObject({ w: 10, h: 10 });
  });

  test("stops at the edge of the layout", () => {
    expect(resizeBox(rack, 5000, 5000, size)).toMatchObject({ w: 800, h: 510 });
  });

  test("follows the turned sides of a turned box", () => {
    expect(resizeBox({ ...rack, rotate: 90 }, 0, 10, size)).toMatchObject({ w: 80, h: 200 });
  });
});

describe("clampLayoutSize", () => {
  test("rounds and keeps the server's range", () => {
    expect([clampLayoutSize(12.6), clampLayoutSize(5), clampLayoutSize(99999)]).toEqual([100, 100, 10000]);
  });
});

describe("removedIds", () => {
  test("lists saved placements missing from the draft", () => {
    const b = { ...rack, entityId: "b" };
    expect(removedIds([rack, b], [b])).toEqual(["a"]);
  });

  test("ignores placements that were only added in the draft", () => {
    expect(removedIds([], [rack])).toEqual([]);
  });
});

describe("unplacedBelow", () => {
  const tree = [
    {
      id: "other",
      name: "Other",
      type: "location",
      children: [{ id: "x", name: "X", type: "location", children: [] }],
    },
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

  test("lists the tree below the root without what is placed", () => {
    expect(unplacedBelow(tree, "root", ["a"]).map(c => c.id)).toEqual(["s", "b"]);
  });

  test("lists nothing for a root that is not in the tree", () => {
    expect(unplacedBelow(tree, "missing", [])).toEqual([]);
  });
});

describe("newPlacement", () => {
  test("starts near the top left and fits a small layout", () => {
    expect(newPlacement({ id: "n", name: "N" }, size)).toMatchObject({ x: 20, y: 20, w: 80, h: 40, rotate: 0 });
    expect(newPlacement({ id: "n", name: "N" }, { width: 50, height: 30 })).toMatchObject({ x: 0, y: 0, w: 50, h: 30 });
  });
});

describe("turnByPointer", () => {
  const box: LayoutPlacement = { entityId: "a", name: "A", x: 0, y: 0, w: 100, h: 100, rotate: 0 };

  test("follows the pointer about the middle", () => {
    expect(turnByPointer(box, { x: 100, y: 50 }, { x: 50, y: 100 }).rotate).toBe(90);
  });

  test("adds to the turn the placement already had", () => {
    expect(turnByPointer({ ...box, rotate: 30 }, { x: 100, y: 50 }, { x: 50, y: 100 }).rotate).toBe(120);
  });

  test("keeps to 15 degree steps with Shift", () => {
    const out = turnByPointer(box, { x: 100, y: 50 }, { x: 100, y: 62 }, true);
    expect(out.rotate % 15).toBe(0);
  });
});
