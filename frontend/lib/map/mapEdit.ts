import type { EntityFieldData, TreeItem } from "~~/lib/api/types/data-contracts";
import { MAP_SIZE, RACK_BOX, RACK_TURN, type MapSize, type RackBox } from "./mapFields";
import type { MapRack } from "./mapPlan";

/** Moves a rack by a distance, keeping its whole box inside the map, in whole units. */
export function moveRack(rack: MapRack, dx: number, dy: number, size: MapSize): MapRack {
  const { box } = rack;
  const x = Math.round(Math.min(Math.max(box.x + dx, 0), Math.max(size.width - box.w, 0)));
  const y = Math.round(Math.min(Math.max(box.y + dy, 0), Math.max(size.height - box.h, 0)));
  return { ...rack, box: { ...box, x, y } };
}

function sameBox(a: RackBox, b: RackBox): boolean {
  return a.x === b.x && a.y === b.y && a.w === b.w && a.h === b.h && a.rotate === b.rotate;
}

/** The racks whose box differs from the saved one. */
export function changedRacks(saved: MapRack[], draft: MapRack[]): MapRack[] {
  const before = new Map(saved.map(r => [r.id, r.box]));
  return draft.filter(r => {
    const b = before.get(r.id);
    return !b || !sameBox(b, r.box);
  });
}

/** The id HomeBox takes for a field that does not exist yet; an empty string is refused as a bad UUID. */
export const NEW_FIELD_ID = "00000000-0000-0000-0000-000000000000";

function numberField(name: string, n: number, old?: EntityFieldData): EntityFieldData {
  // The text copy is what the item pages show, so it is kept in step with the number.
  return {
    booleanValue: false,
    id: NEW_FIELD_ID,
    ...old,
    name,
    type: "number",
    numberValue: Math.round(n),
    textValue: String(Math.round(n)),
  };
}

/** A rack's fields with its box written in; every other field is left as it was. */
export function withBoxFields(fields: EntityFieldData[], box: RackBox): EntityFieldData[] {
  const wanted: Record<string, number> = {
    [RACK_BOX.x]: box.x,
    [RACK_BOX.y]: box.y,
    [RACK_BOX.w]: box.w,
    [RACK_BOX.h]: box.h,
  };
  const hadTurn = fields.some(f => f.name === RACK_TURN.rotate);
  if (box.rotate !== 0 || hadTurn) {
    wanted[RACK_TURN.rotate] = box.rotate;
  }
  const out = fields.map(f => (Object.hasOwn(wanted, f.name) ? numberField(f.name, wanted[f.name]!, f) : f));
  for (const [name, n] of Object.entries(wanted)) {
    if (!fields.some(f => f.name === name)) {
      out.push(numberField(name, n));
    }
  }
  return out;
}

/** The smallest a rack can be made, in map units. */
export const MIN_SIDE = 10;

/** Turns a degree count into the -179 to 180 range the map fields keep. */
export function normalizeTurn(deg: number): number {
  const d = Math.round(deg) % 360;
  if (d > 180) {
    return d - 360;
  }
  return d <= -180 ? d + 360 : d;
}

/** Turns a rack to an angle, or by a number of degrees when `by` is true. */
export function turnRack(rack: MapRack, deg: number, by = false): MapRack {
  return { ...rack, box: { ...rack.box, rotate: normalizeTurn(by ? rack.box.rotate + deg : deg) } };
}

/** A pointer movement on screen, seen from the rack's own turned sides. */
export function toBoxFrame(dx: number, dy: number, rotate: number): { dx: number; dy: number } {
  const r = (-rotate * Math.PI) / 180;
  return { dx: dx * Math.cos(r) - dy * Math.sin(r), dy: dx * Math.sin(r) + dy * Math.cos(r) };
}

/** Grows or shrinks a rack from its bottom right corner; the top left stays put. */
export function resizeRack(rack: MapRack, dx: number, dy: number, size: MapSize): MapRack {
  const { box } = rack;
  const local = toBoxFrame(dx, dy, box.rotate);
  const w = Math.round(Math.min(Math.max(box.w + local.dx, MIN_SIDE), Math.max(size.width - box.x, MIN_SIDE)));
  const h = Math.round(Math.min(Math.max(box.h + local.dy, MIN_SIDE), Math.max(size.height - box.y, MIN_SIDE)));
  return { ...rack, box: { ...box, w, h } };
}

/** A rack's fields with its box taken out, which takes it off the map; other fields are kept. */
export function withoutBoxFields(fields: EntityFieldData[]): EntityFieldData[] {
  const gone = new Set<string>([...Object.values(RACK_BOX), RACK_TURN.rotate]);
  return fields.filter(f => !gone.has(f.name));
}

/** A map location's fields with its size written in; other fields are kept. */
export function withSizeFields(fields: EntityFieldData[], size: MapSize): EntityFieldData[] {
  const wanted: Record<string, number> = { [MAP_SIZE.width]: size.width, [MAP_SIZE.height]: size.height };
  const out = fields.map(f => (Object.hasOwn(wanted, f.name) ? numberField(f.name, wanted[f.name]!, f) : f));
  for (const [name, n] of Object.entries(wanted)) {
    if (!fields.some(f => f.name === name)) {
      out.push(numberField(name, n));
    }
  }
  return out;
}

/** A location's fields without a map size, so it is no longer a layout; other fields are kept. */
export function withoutSizeFields(fields: EntityFieldData[]): EntityFieldData[] {
  const gone = new Set<string>(Object.values(MAP_SIZE));
  return fields.filter(f => !gone.has(f.name));
}

export const MIN_MAP = 100;
export const MAX_MAP = 10000;

/**
 * A size within the limits, and no smaller than `floor` (how far the racks already reach). The floor wins over the upper
 * limit: a layout that is already bigger than the limit is not cut under its racks.
 */
export function clampMapSize(n: number, floor = 0): number {
  const lowest = Math.max(MIN_MAP, Math.ceil(floor));
  return Math.min(Math.max(Math.round(n), lowest), Math.max(MAX_MAP, lowest));
}

/** The right and bottom edges of a rack as drawn: its box turned about its middle. */
function rackEdges(box: MapRack["box"]): { right: number; bottom: number } {
  if (!box.rotate) {
    return { right: box.x + box.w, bottom: box.y + box.h };
  }
  const turn = (box.rotate * Math.PI) / 180;
  const cos = Math.abs(Math.cos(turn));
  const sin = Math.abs(Math.sin(turn));
  const right = box.x + box.w / 2 + (box.w * cos + box.h * sin) / 2;
  const bottom = box.y + box.h / 2 + (box.w * sin + box.h * cos) / 2;
  // cos of 90 degrees is not quite zero; keep the float noise from adding a unit when the size is rounded up.
  return { right: Math.round(right * 1e6) / 1e6, bottom: Math.round(bottom * 1e6) / 1e6 };
}

/** How far right and down the racks reach as drawn, which the layout cannot shrink under. */
export function rackReach(racks: MapRack[]): { width: number; height: number } {
  const edges = racks.map(r => rackEdges(r.box));
  return {
    width: Math.max(0, ...edges.map(e => e.right)),
    height: Math.max(0, ...edges.map(e => e.bottom)),
  };
}

/** Ids of racks that were saved and are no longer in the draft. */
export function removedRacks(saved: MapRack[], draft: MapRack[]): string[] {
  const kept = new Set(draft.map(r => r.id));
  return saved.filter(r => !kept.has(r.id)).map(r => r.id);
}

export type Choice = { id: string; name: string };

/** The locations directly inside the map that are not racks on it yet. */
export function unplacedChildren(tree: TreeItem[], rootId: string, placed: string[]): Choice[] {
  const find = (nodes: TreeItem[]): TreeItem | null => {
    for (const n of nodes) {
      const hit = n.id === rootId ? n : find(n.children ?? []);
      if (hit) {
        return hit;
      }
    }
    return null;
  };
  return (find(tree)?.children ?? []).filter(c => !placed.includes(c.id)).map(c => ({ id: c.id, name: c.name }));
}

/** A starting box for a rack just added, inside the map. */
export function newRack(c: Choice, size: MapSize): MapRack {
  const w = Math.min(80, size.width);
  const h = Math.min(40, size.height);
  return {
    id: c.id,
    name: c.name,
    box: { x: Math.min(20, size.width - w), y: Math.min(20, size.height - h), w, h, rotate: 0 },
  };
}

/** The turn a pointer has made about a rack's middle since it was pressed; Shift keeps to 15 degree steps. */
export function turnRackByPointer(
  start: MapRack,
  pressed: { x: number; y: number },
  now: { x: number; y: number },
  steps = false
): MapRack {
  const { x, y, w, h, rotate } = start.box;
  const cx = x + w / 2;
  const cy = y + h / 2;
  const by = Math.atan2(now.y - cy, now.x - cx) - Math.atan2(pressed.y - cy, pressed.x - cx);
  const deg = rotate + (by * 180) / Math.PI;
  return turnRack(start, steps ? Math.round(deg / 15) * 15 : deg);
}
