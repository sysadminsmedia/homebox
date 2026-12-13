import type { ItemAttachment } from "~~/lib/api/types/data-contracts";
import { PLAN_TITLE, SOURCE_TITLE } from "./floorplan";

/** Files the editor wrote: a source svg and the png shown under the racks, named layout-<time>, the same time for both. */
const OURS = /^layout-(\d+)\.(svg|png)$/;

type Titled = Pick<ItemAttachment, "title">;

const stampOf = (a: Titled) => OURS.exec(a.title)?.[1] ?? null;

/** Floor plan files from this editor or from the companion app; any other picture stays the person's own. */
export function isOurs(a: Titled): boolean {
  return OURS.test(a.title) || a.title === PLAN_TITLE || a.title === SOURCE_TITLE;
}

/**
 * The files a saved drawing replaces: only files this editor named layout-<time>. The companion app's files and any
 * picture someone attached themselves stay, whatever they are titled, because a title is all there is to tell them apart.
 * A source svg with no png of the same time may be a save still in progress in another window (it writes the svg first),
 * so it is left for a later save.
 */
export function replacedBy(attachments: ItemAttachment[] | null | undefined): ItemAttachment[] {
  const written = (attachments ?? []).filter(a => OURS.test(a.title));
  const finished = new Set(written.filter(a => a.title.endsWith(".png")).map(stampOf));
  return written.filter(a => a.title.endsWith(".png") || finished.has(stampOf(a)));
}

/**
 * The svg that holds the shapes to edit again. The editor writes the svg before the png, so the svg with the same time
 * as the primary photo is the one drawn under the racks, whichever of two saves finished last. Without such a pair
 * (a floor plan from the companion app), the newest svg, ours or the companion's; null when there is none.
 */
export function sourceSvgOf(attachments: ItemAttachment[] | null | undefined): ItemAttachment | null {
  const all = attachments ?? [];
  const shown = all.find(a => a.primary && stampOf(a) !== null);
  const paired = shown ? all.find(a => a.title === `layout-${stampOf(shown)}.svg`) : undefined;
  if (paired) {
    return paired;
  }
  const svgs = all.filter(a => isOurs(a) && (a.title.endsWith(".svg") || a.title === SOURCE_TITLE));
  svgs.sort((a, b) => String(b.createdAt).localeCompare(String(a.createdAt)));
  return svgs[0] ?? null;
}
