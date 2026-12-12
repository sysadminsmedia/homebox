import type { EntityOut, ItemAttachment } from "~~/lib/api/types/data-contracts";
import { mapSizeOf, rackBoxOf, type MapSize, type RackBox } from "./mapFields";

export type MapRack = { id: string; name: string; box: RackBox };

export type MapPlan = {
  id: string;
  name: string;
  size: MapSize;
  /** The attachment drawn under the racks, or null. */
  backdrop: string | null;
  racks: MapRack[];
};

/** The picture under the racks: the map's primary photo, else its first photo. SVG source files are not photos. */
export function backdropOf(attachments: ItemAttachment[] | null | undefined): string | null {
  const photos = (attachments ?? []).filter(a => a.type === "photo" && a.mimeType.startsWith("image/"));
  return (photos.find(a => a.primary) ?? photos[0])?.id ?? null;
}

/** A map from its location and the racks inside it. A location without a size is not a map. */
export function planOf(map: EntityOut, racks: EntityOut[]): MapPlan | null {
  const size = mapSizeOf(map);
  if (!size) {
    return null;
  }
  const placed: MapRack[] = [];
  for (const rack of racks) {
    const box = rackBoxOf(rack);
    if (box) {
      placed.push({ id: rack.id, name: rack.name, box });
    }
  }
  return { id: map.id, name: map.name, size, backdrop: backdropOf(map.attachments), racks: placed };
}
