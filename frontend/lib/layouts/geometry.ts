import type { LayoutPlacement } from "~~/lib/api/types/data-contracts";

type Box = Pick<LayoutPlacement, "x" | "y" | "w" | "h" | "rotate">;

/** The SVG transform that turns a placement about its middle; empty when it is not turned. */
export function turnTransform(p: Box): string {
  if (!p.rotate) {
    return "";
  }
  return `rotate(${p.rotate} ${p.x + p.w / 2} ${p.y + p.h / 2})`;
}

/** A label size that fits the smaller side of the box, never below 8 layout units. */
export function labelSize(p: Pick<LayoutPlacement, "w" | "h">): number {
  return Math.max(8, Math.min(p.w, p.h) / 3);
}
