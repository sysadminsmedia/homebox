/** The rack an entity is on: the nearest of its ancestors (or itself) that is a rack of the layout; null if none. */
export function rackFor(pathIds: string[], rackIds: string[]): string | null {
  const racks = new Set(rackIds);
  for (let i = pathIds.length - 1; i >= 0; i--) {
    const id = pathIds[i]!;
    if (racks.has(id)) {
      return id;
    }
  }
  return null;
}

/** The first layout (in the given order) that has a rack holding the entity, with that rack. */
export function layoutFor(
  pathIds: string[],
  layouts: { id: string; rackIds: string[] }[]
): { layoutId: string; rackId: string } | null {
  for (const l of layouts) {
    const rackId = rackFor(pathIds, l.rackIds);
    if (rackId) {
      return { layoutId: l.id, rackId };
    }
  }
  return null;
}
