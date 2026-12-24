export type ContactTarget = {
  entity?: string;
  assetId?: string;
};

const ENTITY_PATH = /\/(?:item|location)\/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})(?:\/|$)/i;
const ASSET_PATH = /\/(?:a|assets)\/(\d[\d-]*)\/?$/;

/**
 * What a link pointed at, so the login screen can ask whose contact details to
 * show. Matches anywhere in the path so a custom app base needs no handling.
 */
export function contactTarget(path: string | null | undefined): ContactTarget {
  const entity = path?.match(ENTITY_PATH)?.[1];
  if (entity) {
    return { entity };
  }

  const assetId = path?.match(ASSET_PATH)?.[1];
  return assetId ? { assetId } : {};
}
