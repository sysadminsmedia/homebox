// Furniture for a floor plan, drawn from above as plain shapes: a sofa, an armchair, a chair, a desk, a table, a round
// table, a bed, a bookcase, a cabinet and a plant. Each is drawn for the size it is given, so its lines stay the same
// weight however it is stretched. The app's own drawings, so they carry no licence of anyone else's.

export type Furniture =
  "sofa" | "armchair" | "chair" | "desk" | "table" | "round-table" | "bed" | "bookcase" | "cabinet" | "plant";

/** Each piece's name and its usual size, in tenths of the map's shorter side. */
export const FURNITURE: Record<Furniture, { name: string; w: number; h: number }> = {
  sofa: { name: "Sofa", w: 2.2, h: 0.9 },
  armchair: { name: "Armchair", w: 0.9, h: 0.9 },
  chair: { name: "Chair", w: 0.5, h: 0.5 },
  desk: { name: "Desk", w: 1.4, h: 0.7 },
  table: { name: "Table", w: 1.6, h: 0.9 },
  "round-table": { name: "Round table", w: 1, h: 1 },
  bed: { name: "Bed", w: 1.5, h: 2 },
  bookcase: { name: "Bookcase", w: 1.6, h: 0.4 },
  cabinet: { name: "Cabinet", w: 1, h: 0.5 },
  plant: { name: "Plant", w: 0.5, h: 0.5 },
};
export const isFurniture = (s: string | null): s is Furniture => !!s && s in FURNITURE;

const INK = "#14202a";
const SOFT = "#e9edf0";
const DARK = "#d6dde2";
const WOOD = "#f3efe8";
const LEAF = "#cfe3d2";

const r1 = (n: number) => Math.round(n * 10) / 10;
const rect = (x: number, y: number, w: number, h: number, fill: string, rx = 0, sw = 2) =>
  `<rect x="${r1(x)}" y="${r1(y)}" width="${r1(w)}" height="${r1(h)}"${rx ? ` rx="${r1(rx)}"` : ""} fill="${fill}" stroke="${INK}" stroke-width="${sw}"/>`;
const line = (x1: number, y1: number, x2: number, y2: number, sw = 1.5) =>
  `<line x1="${r1(x1)}" y1="${r1(y1)}" x2="${r1(x2)}" y2="${r1(y2)}" stroke="${INK}" stroke-width="${sw}"/>`;
const ellipse = (cx: number, cy: number, rx: number, ry: number, fill: string, sw = 2) =>
  `<ellipse cx="${r1(cx)}" cy="${r1(cy)}" rx="${r1(rx)}" ry="${r1(ry)}" fill="${fill}" stroke="${INK}" stroke-width="${sw}"/>`;

/** Cushions or seats along a length: the places their dividers go. */
const dividers = (from: number, to: number, n: number) =>
  Array.from({ length: n - 1 }, (_, i) => from + ((to - from) * (i + 1)) / n);

/** The piece drawn in a box from (0, 0) to (w, h), its back along the top. */
export function furnitureSvg(kind: Furniture, w: number, h: number): string {
  const s = Math.min(w, h);
  switch (kind) {
    case "sofa":
    case "armchair": {
      const back = h * 0.28;
      const arm = Math.min(w * 0.14, s * 0.3);
      const seats = kind === "armchair" ? 1 : Math.max(1, Math.min(4, Math.round((w - 2 * arm) / (h - back))));
      return (
        rect(0, 0, w, h, SOFT, s * 0.12) +
        rect(0, 0, w, back, DARK, s * 0.1) +
        rect(0, 0, arm, h, DARK, s * 0.1) +
        rect(w - arm, 0, arm, h, DARK, s * 0.1) +
        dividers(arm, w - arm, seats)
          .map(x => line(x, back, x, h))
          .join("")
      );
    }
    case "chair":
      return rect(0, h * 0.18, w, h * 0.82, SOFT, s * 0.15) + rect(w * 0.05, 0, w * 0.9, h * 0.24, DARK, s * 0.1);
    case "desk": {
      const drawers = Math.min(w * 0.3, h * 0.9);
      return (
        rect(0, 0, w, h, WOOD, 2) +
        line(w - drawers, 0, w - drawers, h) +
        dividers(0, h, 3)
          .map(y => line(w - drawers, y, w, y, 1))
          .join("")
      );
    }
    case "table":
      return rect(0, 0, w, h, WOOD, s * 0.08) + rect(s * 0.1, s * 0.1, w - s * 0.2, h - s * 0.2, "none", s * 0.05, 1);
    case "round-table":
      return (
        ellipse(w / 2, h / 2, w / 2, h / 2, WOOD) + ellipse(w / 2, h / 2, w / 2 - s * 0.1, h / 2 - s * 0.1, "none", 1)
      );
    case "bed": {
      const pillows = w > h * 0.6 ? 2 : 1;
      const gap = w * 0.06;
      const pw = (w - gap * (pillows + 1)) / pillows;
      return (
        rect(0, 0, w, h, "#fff", s * 0.05) +
        Array.from({ length: pillows }, (_, i) =>
          rect(gap + i * (pw + gap), h * 0.05, pw, h * 0.14, DARK, s * 0.05, 1.5)
        ).join("") +
        rect(0, h * 0.27, w, h * 0.73, SOFT, s * 0.05) +
        line(0, h * 0.35, w, h * 0.35)
      );
    }
    case "bookcase": {
      const bays = Math.max(1, Math.round(w / Math.max(h * 2.2, 1)));
      return (
        rect(0, 0, w, h, DARK) +
        line(0, h * 0.78, w, h * 0.78, 1) +
        dividers(0, w, bays)
          .map(x => line(x, 0, x, h))
          .join("")
      );
    }
    case "cabinet":
      return (
        rect(0, 0, w, h, WOOD) +
        line(0, h * 0.85, w, h * 0.85, 1) +
        line(w / 2, 0, w / 2, h * 0.85, 1) +
        line(w / 2 - s * 0.12, h * 0.7, w / 2 - s * 0.05, h * 0.7, 2) +
        line(w / 2 + s * 0.05, h * 0.7, w / 2 + s * 0.12, h * 0.7, 2)
      );
    case "plant": {
      const cx = w / 2;
      const cy = h / 2;
      const leaves = [0, 60, 120, 180, 240, 300]
        .map(
          a =>
            `<ellipse cx="${r1(cx)}" cy="${r1(cy - h * 0.25)}" rx="${r1(w * 0.12)}" ry="${r1(h * 0.25)}" fill="${LEAF}" stroke="${INK}" stroke-width="1" transform="rotate(${a} ${r1(cx)} ${r1(cy)})"/>`
        )
        .join("");
      return leaves + ellipse(cx, cy, w * 0.16, h * 0.16, DARK, 1.5);
    }
  }
}
