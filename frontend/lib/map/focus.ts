/** A layout is a top-level location and its racks are its children, so an entity's layout and rack are the first two
 * places on its path from the top. Null for a top-level location or an entity with no path. */
export function layoutRackOf(pathIds: string[]): { layoutId: string; rackId: string } | null {
  const [layoutId, rackId] = pathIds;
  return layoutId && rackId ? { layoutId, rackId } : null;
}
