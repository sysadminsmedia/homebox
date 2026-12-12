import type { ItemAttachment } from "~~/lib/api/types/data-contracts";
import { PLAN_TITLE, SOURCE_TITLE } from "./floorplan";

/** Files the editor wrote: a source svg and the png shown under the racks, named layout-<time>. */
const OURS = /^layout-\d+\.(svg|png)$/;

/** Floor plan files from this editor or from the companion app; any other picture stays the person's own. */
export function isOurs(a: Pick<ItemAttachment, "title">): boolean {
  return OURS.test(a.title) || a.title === PLAN_TITLE || a.title === SOURCE_TITLE;
}

/** The files a saved drawing replaces: the SVG sources and the primary photo. A picture someone attached that only shares a title stays. */
export function replacedBy(attachments: ItemAttachment[] | null | undefined): ItemAttachment[] {
  return (attachments ?? []).filter(
    a => isOurs(a) && (a.primary || a.title.endsWith(".svg") || a.title === SOURCE_TITLE)
  );
}

/** The newest svg that holds the shapes to edit again (ours or the companion's); null when there is none. */
export function sourceSvgOf(attachments: ItemAttachment[] | null | undefined): ItemAttachment | null {
  const svgs = (attachments ?? []).filter(a => isOurs(a) && (a.title.endsWith(".svg") || a.title === SOURCE_TITLE));
  svgs.sort((a, b) => String(b.createdAt).localeCompare(String(a.createdAt)));
  return svgs[0] ?? null;
}
