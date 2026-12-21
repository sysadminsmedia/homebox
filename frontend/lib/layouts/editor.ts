import type { LayoutPlacement, PlacementIn, TreeItem } from "~~/lib/api/types/data-contracts";

export type Size = { width: number; height: number };

/** Moves a placement by a distance, keeping its whole box inside the layout, in whole units. */
export function moveBox(p: LayoutPlacement, dx: number, dy: number, size: Size): LayoutPlacement {
  const x = Math.round(Math.min(Math.max(p.x + dx, 0), Math.max(size.width - p.w, 0)));
  const y = Math.round(Math.min(Math.max(p.y + dy, 0), Math.max(size.height - p.h, 0)));
  return { ...p, x, y };
}

/** The placements that differ from the saved ones, shaped for the save call. */
export function changedPlacements(saved: LayoutPlacement[], draft: LayoutPlacement[]): PlacementIn[] {
  const before = new Map(saved.map(p => [p.entityId, p]));
  const out: PlacementIn[] = [];
  for (const p of draft) {
    const b = before.get(p.entityId);
    if (b && b.x === p.x && b.y === p.y && b.w === p.w && b.h === p.h && b.rotate === p.rotate) {
      continue;
    }
    out.push({
      entityId: p.entityId,
      x: p.x,
      y: p.y,
      w: p.w,
      h: p.h,
      rotate: p.rotate,
      pictureId: p.pictureId ?? null,
    });
  }
  return out;
}

/** The smallest a placement can be made, in layout units. */
export const MIN_SIDE = 10;

/** Turns a degree count into the -179 to 180 range the server keeps. */
export function normalizeTurn(deg: number): number {
  const d = Math.round(deg) % 360;
  if (d > 180) {
    return d - 360;
  }
  return d <= -180 ? d + 360 : d;
}

/** Turns a placement to an angle, or by a number of degrees when `by` is true. */
export function turnBox(p: LayoutPlacement, deg: number, by = false): LayoutPlacement {
  return { ...p, rotate: normalizeTurn(by ? p.rotate + deg : deg) };
}

/** A pointer movement on screen, seen from the placement's own turned sides. */
export function toBoxFrame(dx: number, dy: number, rotate: number): { dx: number; dy: number } {
  const r = (-rotate * Math.PI) / 180;
  return { dx: dx * Math.cos(r) - dy * Math.sin(r), dy: dx * Math.sin(r) + dy * Math.cos(r) };
}

/** Grows or shrinks the placement from its bottom right corner; the top left stays put. */
export function resizeBox(p: LayoutPlacement, dx: number, dy: number, size: Size): LayoutPlacement {
  const local = toBoxFrame(dx, dy, p.rotate);
  const w = Math.round(Math.min(Math.max(p.w + local.dx, MIN_SIDE), Math.max(size.width - p.x, MIN_SIDE)));
  const h = Math.round(Math.min(Math.max(p.h + local.dy, MIN_SIDE), Math.max(size.height - p.y, MIN_SIDE)));
  return { ...p, w, h };
}

/** The most the server accepts either way, and the least, for the size of a layout. */
export const MIN_LAYOUT = 100;
export const MAX_LAYOUT = 10000;

export function clampLayoutSize(n: number): number {
  return Math.min(Math.max(Math.round(n), MIN_LAYOUT), MAX_LAYOUT);
}

/** Ids of placements that were saved and are no longer in the draft. */
export function removedIds(saved: LayoutPlacement[], draft: LayoutPlacement[]): string[] {
  const kept = new Set(draft.map(p => p.entityId));
  return saved.filter(p => !kept.has(p.entityId)).map(p => p.entityId);
}

export type Choice = { id: string; name: string };

/** Everything below the layout's location that is not placed yet, in tree order. */
export function unplacedBelow(tree: TreeItem[], rootId: string, placed: string[]): Choice[] {
  const find = (nodes: TreeItem[]): TreeItem | null => {
    for (const n of nodes) {
      const hit = n.id === rootId ? n : find(n.children ?? []);
      if (hit) {
        return hit;
      }
    }
    return null;
  };
  const out: Choice[] = [];
  const walk = (nodes: TreeItem[]) => {
    for (const n of nodes) {
      if (!placed.includes(n.id)) {
        out.push({ id: n.id, name: n.name });
      }
      walk(n.children ?? []);
    }
  };
  walk(find(tree)?.children ?? []);
  return out;
}

/** A starting box for something just added, inside the layout. */
export function newPlacement(c: Choice, size: Size): LayoutPlacement {
  const w = Math.min(80, size.width);
  const h = Math.min(40, size.height);
  return {
    entityId: c.id,
    name: c.name,
    x: Math.min(20, size.width - w),
    y: Math.min(20, size.height - h),
    w,
    h,
    rotate: 0,
  };
}

/** The turn a pointer has made about a placement's middle since it was pressed; Shift keeps to 15 degree steps. */
export function turnByPointer(
  start: LayoutPlacement,
  pressed: { x: number; y: number },
  now: { x: number; y: number },
  steps = false
): LayoutPlacement {
  const cx = start.x + start.w / 2;
  const cy = start.y + start.h / 2;
  const by = Math.atan2(now.y - cy, now.x - cx) - Math.atan2(pressed.y - cy, pressed.x - cx);
  const deg = start.rotate + (by * 180) / Math.PI;
  return turnBox(start, steps ? Math.round(deg / 15) * 15 : deg);
}
