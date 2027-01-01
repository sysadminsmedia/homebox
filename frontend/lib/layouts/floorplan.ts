// A map's floor plan as shapes the app can edit: walls (solid lines, or dashed for an open edge between rooms), boxes
// (rooms, benches, round things, and door gaps drawn in the floor colour over a wall), outlines with any number of
// corners (an L-shaped room, an angled counter), furniture, labels, and pictures. It is kept in HomeBox as an SVG file
// any SVG editor opens: each shape is one plain element marked with `data-shape`, so the app reads back what it drew,
// and keeps anything else in the file as it found it. Boxes, furniture, labels and pictures turn about their centre;
// walls and outlines turn by moving their corners. Shapes are drawn in order, so later ones cover earlier ones.
import { FURNITURE, furnitureSvg, isFurniture, type Furniture } from "./furniture";

export type BoxStyle = "room" | "bench" | "round" | "door";
export type OutlineStyle = "room" | "bench" | "wall";

export interface Wall {
  kind: "wall";
  id: string;
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  dashed: boolean;
}
export interface Box {
  kind: "box";
  id: string;
  x: number;
  y: number;
  w: number;
  h: number;
  /** Degrees clockwise, about the box's centre. */
  rotate: number;
  style: BoxStyle;
}
export interface Label {
  kind: "label";
  id: string;
  /** The middle of the text's baseline. */
  x: number;
  y: number;
  text: string;
  small: boolean;
  rotate: number;
}
export interface Picture {
  kind: "picture";
  id: string;
  x: number;
  y: number;
  w: number;
  h: number;
  rotate: number;
  /** The picture itself, as a data: URL, so the drawing stays one file. */
  href: string;
}
/** A piece of furniture, drawn for its size. */
export interface Item {
  kind: "item";
  id: string;
  x: number;
  y: number;
  w: number;
  h: number;
  rotate: number;
  piece: Furniture;
}
/** Corners joined by straight lines: closed all round, or open (a wall that bends). */
export interface Outline {
  kind: "outline";
  id: string;
  points: [number, number][];
  closed: boolean;
  /** Filled as a room or a bench, or only its lines (a wall). */
  style: OutlineStyle;
}
/** Something in the file the app did not draw: drawn as it is, not editable. */
export interface Other {
  kind: "other";
  id: string;
  markup: string;
}
export type Shape = Wall | Box | Item | Outline | Label | Picture | Other;
/** Shapes with a place, a size and a turn. */
export type Sized = Box | Item | Picture;
export type ShapeKind = Shape["kind"];

export interface Drawing {
  width: number;
  height: number;
  shapes: Shape[];
  /** The number in the next new shape's id. */
  next: number;
}

export const PLAN_TITLE = "Floor plan";
/** The title of a floor plan's SVG attachment, beside its PNG picture. */
export const sourceTitle = (title: string): string => `${title} (SVG source)`;
export const SOURCE_TITLE = sourceTitle(PLAN_TITLE);

/** The smallest a box or picture gets, and the shortest wall, in map units. */
export const MIN_SIZE = 4;

const INK = "#14202a";
const MUTE = "#55636d";
const FONT = "Arial, Helvetica, sans-serif";

const round = (n: number) => Math.round(n * 10) / 10;
const esc = (s: string) => s.replace(/[&<>"']/g, c => `&#${c.charCodeAt(0)};`);
/** An angle in degrees, from -180 (excluded) to 180. */
export const angle = (a: number): number => {
  const r = ((Math.round(a) % 360) + 360) % 360;
  return r > 180 ? r - 360 : r;
};

const turn = (rotate: number, cx: number, cy: number) =>
  rotate ? ` transform="rotate(${rotate} ${round(cx)} ${round(cy)})"` : "";

const BOX_LOOK: Record<BoxStyle, string> = {
  room: `fill="#fff" stroke="${INK}" stroke-width="4"`,
  bench: `fill="#f6f6f7" stroke="${MUTE}" stroke-width="2" rx="3"`,
  round: `fill="#f6f6f7" stroke="${MUTE}" stroke-width="2"`,
  door: `fill="#fff"`,
};
const OUTLINE_LOOK: Record<OutlineStyle, string> = {
  room: `fill="#fff" stroke="${INK}" stroke-width="4" stroke-linejoin="miter"`,
  bench: `fill="#f6f6f7" stroke="${MUTE}" stroke-width="2"`,
  wall: `fill="none" stroke="${INK}" stroke-width="4" stroke-linejoin="miter" stroke-linecap="square"`,
};
const pointsText = (p: [number, number][]) => p.map(([x, y]) => `${round(x)},${round(y)}`).join(" ");

/** One shape as an SVG element. */
export function shapeSvg(s: Shape): string {
  switch (s.kind) {
    case "wall":
      return (
        `<line data-shape="wall"${s.dashed ? ' data-dashed="true"' : ""} x1="${round(s.x1)}" y1="${round(s.y1)}" ` +
        `x2="${round(s.x2)}" y2="${round(s.y2)}" ` +
        (s.dashed
          ? `stroke="${MUTE}" stroke-width="2" stroke-dasharray="10 7"/>`
          : `stroke="${INK}" stroke-width="4" stroke-linecap="square"/>`)
      );
    case "box":
      if (s.style === "round")
        return (
          `<ellipse data-shape="box" data-style="round" cx="${round(s.x + s.w / 2)}" cy="${round(s.y + s.h / 2)}" ` +
          `rx="${round(s.w / 2)}" ry="${round(s.h / 2)}" ${BOX_LOOK.round}` +
          `${turn(s.rotate, s.x + s.w / 2, s.y + s.h / 2)}/>`
        );
      return (
        `<rect data-shape="box" data-style="${s.style}" x="${round(s.x)}" y="${round(s.y)}" ` +
        `width="${round(s.w)}" height="${round(s.h)}" ${BOX_LOOK[s.style]}` +
        `${turn(s.rotate, s.x + s.w / 2, s.y + s.h / 2)}/>`
      );
    case "item":
      return (
        `<g data-shape="item" data-piece="${s.piece}" data-box="${round(s.x)} ${round(s.y)} ${round(s.w)} ${round(s.h)}" ` +
        `transform="translate(${round(s.x)} ${round(s.y)})${s.rotate ? ` rotate(${s.rotate} ${round(s.w / 2)} ${round(s.h / 2)})` : ""}">` +
        furnitureSvg(s.piece, s.w, s.h) +
        `</g>`
      );
    case "outline":
      return (
        `<${s.closed ? "polygon" : "polyline"} data-shape="outline" data-style="${s.style}" ` +
        `points="${pointsText(s.points)}" ${s.closed ? OUTLINE_LOOK[s.style] : OUTLINE_LOOK.wall}/>`
      );
    case "label":
      return (
        `<text data-shape="label"${s.small ? ' data-small="true"' : ""} x="${round(s.x)}" y="${round(s.y)}" ` +
        `font-family="${FONT}" font-weight="700" font-size="${s.small ? 15 : 22}" fill="${MUTE}" ` +
        `text-anchor="middle"${turn(s.rotate, s.x, s.y)}>${esc(s.text)}</text>`
      );
    case "picture":
      return (
        `<image data-shape="picture" x="${round(s.x)}" y="${round(s.y)}" width="${round(s.w)}" ` +
        `height="${round(s.h)}" preserveAspectRatio="none" href="${esc(s.href)}"` +
        `${turn(s.rotate, s.x + s.w / 2, s.y + s.h / 2)}/>`
      );
    case "other":
      return s.markup;
  }
}

/** The drawing as a standalone SVG document. */
export function drawingSvg(d: Drawing): string {
  return (
    `<svg xmlns="http://www.w3.org/2000/svg" width="${d.width}" height="${d.height}" ` +
    `viewBox="0 0 ${d.width} ${d.height}" data-drawing="1">\n` +
    d.shapes.map(s => shapeSvg(s) + "\n").join("") +
    `</svg>\n`
  );
}

export const emptyDrawing = (width: number, height: number): Drawing => ({
  width,
  height,
  shapes: [],
  next: 1,
});

/** A drawing holding one picture, as big as fits the map with its own proportions, centred. */
export function pictureDrawing(href: string, width: number, height: number, aspect = width / height): Drawing {
  const w = Math.min(width, height * aspect);
  const h = w / aspect;
  return {
    width,
    height,
    shapes: [
      {
        kind: "picture",
        id: "s1",
        x: round((width - w) / 2),
        y: round((height - h) / 2),
        w: round(w),
        h: round(h),
        rotate: 0,
        href,
      },
    ],
    next: 2,
  };
}

const num = (el: Element, name: string) => Number(el.getAttribute(name) ?? 0) || 0;
const rotationOf = (el: Element) => Number(/rotate\(\s*(-?[\d.]+)/.exec(el.getAttribute("transform") ?? "")?.[1] ?? 0);

/** UTF-8 text as base64, for a data: URL. */
function base64(text: string): string {
  const bytes = new TextEncoder().encode(text);
  let s = "";
  for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(s);
}

/**
 * The drawing an SVG file holds. A file the app drew gives back its shapes; any other SVG (drawn elsewhere) comes in
 * whole as one picture, to move, resize and draw over. Needs a DOMParser (the browser's, or jsdom's in tests).
 */
export function parseDrawing(svg: string, width: number, height: number): Drawing {
  const doc = new DOMParser().parseFromString(svg, "image/svg+xml");
  const root = doc.documentElement;
  if (doc.querySelector("parsererror") || root.nodeName !== "svg")
    throw new Error("The floor plan file is not an SVG picture.");
  if (!root.hasAttribute("data-drawing")) {
    const box = (root.getAttribute("viewBox") ?? "").split(/[\s,]+/).map(Number);
    const w = box.length === 4 ? box[2]! : num(root, "width");
    const h = box.length === 4 ? box[3]! : num(root, "height");
    return pictureDrawing(
      `data:image/svg+xml;base64,${base64(svg)}`,
      width,
      height,
      w > 0 && h > 0 ? w / h : undefined
    );
  }
  const shapes: Shape[] = [];
  let n = 1;
  for (const el of Array.from(root.children)) {
    const id = `s${n++}`;
    const kind = el.getAttribute("data-shape");
    if (kind === "wall")
      shapes.push({
        kind,
        id,
        x1: num(el, "x1"),
        y1: num(el, "y1"),
        x2: num(el, "x2"),
        y2: num(el, "y2"),
        dashed: el.getAttribute("data-dashed") === "true",
      });
    else if (kind === "box") {
      const style = el.getAttribute("data-style");
      const round = el.nodeName === "ellipse";
      shapes.push({
        kind,
        id,
        x: round ? num(el, "cx") - num(el, "rx") : num(el, "x"),
        y: round ? num(el, "cy") - num(el, "ry") : num(el, "y"),
        w: round ? num(el, "rx") * 2 : num(el, "width"),
        h: round ? num(el, "ry") * 2 : num(el, "height"),
        rotate: rotationOf(el),
        style: style === "bench" || style === "door" || style === "round" ? style : "room",
      });
    } else if (kind === "item" && isFurniture(el.getAttribute("data-piece"))) {
      const [x = 0, y = 0, w = 1, h = 1] = (el.getAttribute("data-box") ?? "").split(/\s+/).map(Number);
      shapes.push({
        kind,
        id,
        x,
        y,
        w,
        h,
        rotate: rotationOf(el),
        piece: el.getAttribute("data-piece") as Furniture,
      });
    } else if (kind === "outline") {
      const style = el.getAttribute("data-style");
      const points = (el.getAttribute("points") ?? "")
        .trim()
        .split(/\s+/)
        .map(p => p.split(",").map(Number) as [number, number])
        .filter(p => p.length === 2 && p.every(Number.isFinite));
      shapes.push({
        kind,
        id,
        points,
        closed: el.nodeName === "polygon",
        style: style === "bench" || style === "wall" ? style : "room",
      });
    } else if (kind === "label")
      shapes.push({
        kind,
        id,
        x: num(el, "x"),
        y: num(el, "y"),
        text: el.textContent ?? "",
        small: el.getAttribute("data-small") === "true",
        rotate: rotationOf(el),
      });
    else if (kind === "picture")
      shapes.push({
        kind,
        id,
        x: num(el, "x"),
        y: num(el, "y"),
        w: num(el, "width"),
        h: num(el, "height"),
        rotate: rotationOf(el),
        href: el.getAttribute("href") ?? el.getAttribute("xlink:href") ?? "",
      });
    else shapes.push({ kind: "other", id, markup: new XMLSerializer().serializeToString(el) });
  }
  return { width, height, shapes, next: n };
}

/** What "Add" makes: a wall, a dashed line, a room, a bench, a round thing, a door gap, an outline or a label. */
export type NewShape = "wall" | "dashed" | "room" | "bench" | "round" | "door" | "outline" | "label";

/** A new shape in the middle of the map, sized to it. */
export function addShape(d: Drawing, what: NewShape): { drawing: Drawing; id: string } {
  const id = `s${d.next}`;
  const cx = d.width / 2;
  const cy = d.height / 2;
  const side = Math.max(40, Math.round(Math.min(d.width, d.height) / 5));
  const shape: Shape =
    what === "wall" || what === "dashed"
      ? {
          kind: "wall",
          id,
          x1: cx - side,
          y1: cy,
          x2: cx + side,
          y2: cy,
          dashed: what === "dashed",
        }
      : what === "label"
        ? { kind: "label", id, x: cx, y: cy, text: "Room", small: false, rotate: 0 }
        : what === "outline"
          ? {
              kind: "outline",
              id,
              // An L, to bend into any shape.
              points: [
                [cx - side, cy - side / 2],
                [cx + side, cy - side / 2],
                [cx + side, cy + side / 2],
                [cx, cy + side / 2],
                [cx, cy + side * 1.5],
                [cx - side, cy + side * 1.5],
              ],
              closed: true,
              style: "room",
            }
          : {
              kind: "box",
              id,
              ...(what === "door"
                ? { x: cx - 20, y: cy - 4, w: 40, h: 8 }
                : what === "bench"
                  ? { x: cx - side / 2, y: cy - 15, w: side, h: 30 }
                  : what === "round"
                    ? { x: cx - side / 4, y: cy - side / 4, w: side / 2, h: side / 2 }
                    : { x: cx - side, y: cy - side / 2, w: side * 2, h: side }),
              rotate: 0,
              style: what,
            };
  return { drawing: { ...d, shapes: [...d.shapes, shape], next: d.next + 1 }, id };
}

/** A piece of furniture in the middle of the map, at its usual size for the map. */
export function addFurniture(d: Drawing, piece: Furniture): { drawing: Drawing; id: string } {
  const id = `s${d.next}`;
  const unit = Math.min(d.width, d.height) / 10;
  const w = round(FURNITURE[piece].w * unit);
  const h = round(FURNITURE[piece].h * unit);
  const shape: Item = {
    kind: "item",
    id,
    x: round((d.width - w) / 2),
    y: round((d.height - h) / 2),
    w,
    h,
    rotate: 0,
    piece,
  };
  return { drawing: { ...d, shapes: [...d.shapes, shape], next: d.next + 1 }, id };
}

/** An outline with one more corner: the middle of its longest side. */
export function addCorner(d: Drawing, id: string): Drawing {
  const s = d.shapes.find(x => x.id === id);
  if (s?.kind !== "outline" || s.points.length < 2) return d;
  const n = s.points.length;
  let best = 0;
  let len = -1;
  for (let i = 0; i < (s.closed ? n : n - 1); i++) {
    const [ax, ay] = s.points[i]!;
    const [bx, by] = s.points[(i + 1) % n]!;
    const l = Math.hypot(bx - ax, by - ay);
    if (l > len) [best, len] = [i, l];
  }
  const [ax, ay] = s.points[best]!;
  const [bx, by] = s.points[(best + 1) % n]!;
  const points = [...s.points];
  points.splice(best + 1, 0, [round((ax + bx) / 2), round((ay + by) / 2)]);
  return changeShape(d, id, { points });
}

/** An outline with its last corner taken away; it keeps at least three (two when open). */
export function removeCorner(d: Drawing, id: string): Drawing {
  const s = d.shapes.find(x => x.id === id);
  if (s?.kind !== "outline" || s.points.length <= (s.closed ? 3 : 2)) return d;
  return changeShape(d, id, { points: s.points.slice(0, -1) });
}

/** A picture added in the middle of the map, half its size or less, with the picture's own proportions. */
export function addPicture(d: Drawing, href: string, aspect: number): { drawing: Drawing; id: string } {
  const id = `s${d.next}`;
  const w = Math.min(d.width / 2, (d.height / 2) * aspect);
  const h = w / aspect;
  const shape: Picture = {
    kind: "picture",
    id,
    x: round((d.width - w) / 2),
    y: round((d.height - h) / 2),
    w: round(w),
    h: round(h),
    rotate: 0,
    href,
  };
  return { drawing: { ...d, shapes: [...d.shapes, shape], next: d.next + 1 }, id };
}

/** Changes a shape's fields: sizes stay at least MIN_SIZE, angles between -180 and 180, numbers rounded. */
export function changeShape(d: Drawing, id: string, patch: Partial<Shape>): Drawing {
  let changed = false;
  const shapes = d.shapes.map(s => {
    if (s.id !== id || s.kind === "other") return s;
    const next = { ...s, ...patch, id, kind: s.kind } as Shape;
    for (const k of ["x", "y", "w", "h", "x1", "y1", "x2", "y2"] as const)
      if (k in next) (next as unknown as Record<string, number>)[k] = round(Number(next[k as keyof Shape]) || 0);
    if ("w" in next) next.w = Math.max(MIN_SIZE, next.w);
    if ("h" in next) next.h = Math.max(MIN_SIZE, next.h);
    if ("rotate" in next) next.rotate = angle(next.rotate);
    if (next.kind === "outline") next.points = next.points.map(([x, y]) => [round(x), round(y)]);
    if (JSON.stringify(next) !== JSON.stringify(s)) changed = true;
    return next;
  });
  return changed ? { ...d, shapes } : d;
}

export function removeShape(d: Drawing, id: string): Drawing {
  return { ...d, shapes: d.shapes.filter(s => s.id !== id) };
}

/** Moves a shape to the top (drawn last) or the bottom (drawn first). */
export function reorder(d: Drawing, id: string, to: "front" | "back"): Drawing {
  const s = d.shapes.find(x => x.id === id);
  if (!s) return d;
  const rest = d.shapes.filter(x => x.id !== id);
  return { ...d, shapes: to === "front" ? [...rest, s] : [s, ...rest] };
}

/** The fields of a shape moved by (dx, dy). */
export function moved(s: Shape, dx: number, dy: number): Partial<Shape> {
  if (s.kind === "wall") return { x1: s.x1 + dx, y1: s.y1 + dy, x2: s.x2 + dx, y2: s.y2 + dy };
  if (s.kind === "other") return {};
  if (s.kind === "outline") return { points: s.points.map(([x, y]) => [x + dx, y + dy]) };
  return { x: s.x + dx, y: s.y + dy };
}

/**
 * The fields of a box or picture whose far corner (bottom right before turning) was dragged by (dx, dy) on the map:
 * the drag is measured along the shape's own sides, and the opposite corner stays where it was.
 */
export function resized(s: Sized, dx: number, dy: number): Partial<Sized> {
  const a = (s.rotate * Math.PI) / 180;
  const cos = Math.cos(a);
  const sin = Math.sin(a);
  const w = Math.max(MIN_SIZE, s.w + dx * cos + dy * sin);
  const h = Math.max(MIN_SIZE, s.h - dx * sin + dy * cos);
  // The corner that stays: the top left, turned about the old centre.
  const cx = s.x + s.w / 2;
  const cy = s.y + s.h / 2;
  const tlx = cx - (s.w / 2) * cos + (s.h / 2) * sin;
  const tly = cy - (s.w / 2) * sin - (s.h / 2) * cos;
  const ncx = tlx + (w / 2) * cos - (h / 2) * sin;
  const ncy = tly + (w / 2) * sin + (h / 2) * cos;
  return { x: ncx - w / 2, y: ncy - h / 2, w, h };
}

/** What changed between two drawings, in a few words each, for the list shown before saving. */
export function drawingChanges(start: Drawing, now: Drawing): string[] {
  const was = new Map(start.shapes.map(s => [s.id, JSON.stringify(s)]));
  const ids = new Set(now.shapes.map(s => s.id));
  const added = now.shapes.filter(s => !was.has(s.id)).length;
  const changed = now.shapes.filter(s => was.has(s.id) && was.get(s.id) !== JSON.stringify(s)).length;
  const removed = start.shapes.filter(s => !ids.has(s.id)).length;
  const order =
    !added && !removed && !changed && start.shapes.map(s => s.id).join() !== now.shapes.map(s => s.id).join();
  const n = (k: number, what: string) => `${k} ${k === 1 ? "shape" : "shapes"} ${what}`;
  return [
    ...(start.width !== now.width || start.height !== now.height ? [`Map size ${now.width} × ${now.height}`] : []),
    ...(added ? [n(added, "added")] : []),
    ...(changed ? [n(changed, "changed")] : []),
    ...(removed ? [n(removed, "deleted")] : []),
    ...(order ? ["Shapes put in a new order"] : []),
  ];
}

/** The map's size, within limits and never less than `reach` (the farthest a rack extends); shapes stay as they are. */
export function resizeDrawing(d: Drawing, width: number, height: number, reach = { w: 0, h: 0 }): Drawing {
  const clamp = (n: number, lo: number) => Math.min(Math.max(Math.round(n), lo), 10000);
  const w = clamp(width, Math.max(100, reach.w));
  const h = clamp(height, Math.max(100, reach.h));
  return w === d.width && h === d.height ? d : { ...d, width: w, height: h };
}

/** What a shape is called in the panel. */
export function shapeName(s: Shape): string {
  if (s.kind === "wall") return s.dashed ? "Dashed line" : "Wall";
  if (s.kind === "box") return { room: "Room", bench: "Bench", round: "Round", door: "Door gap" }[s.style];
  if (s.kind === "item") return FURNITURE[s.piece].name;
  if (s.kind === "outline") return s.closed ? "Outline" : "Bent wall";
  if (s.kind === "label") return `Label "${s.text}"`;
  if (s.kind === "picture") return "Picture";
  return "Shape drawn elsewhere";
}
