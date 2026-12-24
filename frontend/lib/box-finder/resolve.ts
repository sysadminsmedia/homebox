import type { ItemsQuery } from "../api/classes/items";
import type { EntityListResult, EntityOut, EntitySummary } from "../api/types/data-contracts";
import { assetIdFromInput, emptyTarget, isBoxCodeField, normalizeAssetId, type BoxTarget } from "./target";

/** What the user asked to find. */
export type TargetRef =
  | { type: "entity"; id: string; name?: string }
  | { type: "asset"; assetId: string }
  | { type: "code"; code: string };

export interface ContainerRef {
  id: string;
  name: string;
  isLocation: boolean;
  assetId: string;
}

export interface ResolvedTarget {
  target: BoxTarget;
  containers: ContainerRef[];
  contents: EntitySummary[];
  /** Nothing in the inventory matches; only the label text can be matched. */
  notFound: boolean;
}

type Response<T> = Promise<{ data: T; error: unknown }>;

/** The part of the user API resolution needs. */
export interface BoxFinderApi {
  items: {
    get(id: string): Response<EntityOut>;
    getAll(query: ItemsQuery): Response<EntityListResult>;
    fields: {
      getAll(): Response<string[]>;
      getAllValues(field: string): Response<string[]>;
    };
  };
  assets: {
    get(id: string): Response<{ items: EntitySummary[] }>;
  };
}

async function unwrap<T>(response: Response<T>): Promise<T> {
  const { data, error } = await response;
  if (error) throw new Error("box finder lookup failed");
  return data;
}

/** Identifiers that can be matched before, or without, asking the server. */
export function targetFromRef(ref: TargetRef): BoxTarget {
  const target = emptyTarget();
  if (ref.type === "entity") {
    target.entityIds.push(ref.id.toLowerCase());
  } else if (ref.type === "asset") {
    const assetId = normalizeAssetId(ref.assetId);
    if (assetId) target.assetIds.push(assetId);
  } else {
    target.codes.push(ref.code.trim());
  }
  return target;
}

export function findBoxCode(entity: Pick<EntityOut, "fields">): string | null {
  const field = entity.fields?.find(f => isBoxCodeField(f.name) && f.textValue.trim());
  return field ? field.textValue.trim() : null;
}

/** The places an item may be looked for, most likely first. */
export function originOptions(item: EntityOut, hasChildren: boolean): TargetRef[] {
  const options: TargetRef[] = [];
  const code = findBoxCode(item);
  if (code) options.push({ type: "code", code });

  const container = item.locationId ? item.location : (item.parent ?? item.location);
  if (container) options.push({ type: "entity", id: container.id, name: container.name });

  const self: TargetRef = { type: "entity", id: item.id, name: item.name };
  if (hasChildren) options.unshift(self);
  else options.push(self);
  return options;
}

// The server ignores an empty filter and returns the whole inventory, so none of
// these may be sent without a value.

async function inLocations(api: BoxFinderApi, ids: string[]): Promise<EntitySummary[]> {
  if (ids.length === 0) return [];
  return (await unwrap(api.items.getAll({ parentIds: ids }))).items;
}

async function childItems(api: BoxFinderApi, ids: string[]): Promise<EntitySummary[]> {
  if (ids.length === 0) return [];
  return (await unwrap(api.items.getAll({ parentItemIds: ids }))).items;
}

function unique(entities: EntitySummary[]): EntitySummary[] {
  return [...new Map(entities.map(e => [e.id, e])).values()];
}

function containerRef(entity: EntitySummary | EntityOut): ContainerRef {
  return {
    id: entity.id,
    name: entity.name,
    isLocation: !!entity.entityType?.isLocation,
    assetId: entity.assetId,
  };
}

function addIdentity(target: BoxTarget, entity: EntitySummary | EntityOut) {
  const id = entity.id.toLowerCase();
  if (!target.entityIds.includes(id)) target.entityIds.push(id);
  const assetId = normalizeAssetId(entity.assetId ?? "");
  if (assetId && !target.assetIds.includes(assetId)) target.assetIds.push(assetId);
}

/** Loads one entity used as a target: its identifiers and what it holds. */
async function expandEntity(api: BoxFinderApi, id: string, target: BoxTarget) {
  const entity = await unwrap(api.items.get(id));
  const isLocation = !!entity.entityType?.isLocation;
  addIdentity(target, entity);

  let contents: EntitySummary[];
  let hasChildren = false;
  if (isLocation) {
    contents = [...(entity.children ?? []), ...(await inLocations(api, [entity.id]))];
  } else {
    const children = await childItems(api, [entity.id]);
    hasChildren = children.length > 0;
    // A child with its own location is stored somewhere else.
    contents = children.filter(child => !child.location);
  }

  // A loose item tagged with a Box Code is in that box, not the box itself.
  const code = findBoxCode(entity);
  if (code && (isLocation || hasChildren) && !target.codes.includes(code)) target.codes.push(code);

  return { entity, contents, isContainer: isLocation || hasChildren };
}

async function resolveAsset(api: BoxFinderApi, assetId: string, result: ResolvedTarget) {
  const { items } = await unwrap(api.assets.get(assetId));
  for (const found of items) {
    const { entity, contents, isContainer } = await expandEntity(api, found.id, result.target);
    result.containers.push(containerRef(entity));
    result.contents.push(...(isContainer ? contents : [found]));
  }
  result.notFound = items.length === 0;
}

async function withBoxCode(api: BoxFinderApi, code: string) {
  const wanted = code.toLowerCase();
  const filters: string[] = [];
  const names = (await unwrap(api.items.fields.getAll())).filter(isBoxCodeField);
  for (const name of names) {
    const values = await unwrap(api.items.fields.getAllValues(name));
    for (const value of values) {
      if (value.trim().toLowerCase() === wanted) filters.push(`${name}=${value}`);
    }
  }
  if (filters.length === 0) return { items: [], locations: [] };

  const [items, locations] = await Promise.all([
    unwrap(api.items.getAll({ fields: filters })),
    unwrap(api.items.getAll({ fields: filters, isLocation: true })),
  ]);
  return { items: items.items, locations: locations.items };
}

async function resolveCode(api: BoxFinderApi, code: string, result: ResolvedTarget) {
  const { items, locations } = await withBoxCode(api, code);

  if (items.length === 0 && locations.length === 0) {
    // Only now may the text be an asset ID, so a numeric Box Code never drags
    // in an unrelated asset.
    const assetId = assetIdFromInput(code);
    if (assetId) await resolveAsset(api, assetId, result);
    else result.notFound = true;
    return;
  }

  // Only locations are identified by their own labels: an item carrying the code
  // is inside the box, so seeing its label elsewhere is not finding the box.
  for (const location of locations) {
    addIdentity(result.target, location);
    result.containers.push(containerRef(location));
    const entity = await unwrap(api.items.get(location.id));
    result.contents.push(...(entity.children ?? []));
  }
  result.contents.push(
    ...(await inLocations(
      api,
      locations.map(l => l.id)
    ))
  );

  const children = await childItems(
    api,
    items.map(i => i.id)
  );
  result.containers.push(...items.filter(i => children.some(c => c.parent?.id === i.id)).map(containerRef));
  result.contents.push(...items, ...children.filter(child => !child.location));
}

export async function resolveTarget(api: BoxFinderApi, ref: TargetRef): Promise<ResolvedTarget> {
  const result: ResolvedTarget = { target: targetFromRef(ref), containers: [], contents: [], notFound: false };

  if (ref.type === "entity") {
    const { entity, contents } = await expandEntity(api, ref.id, result.target);
    result.containers.push(containerRef(entity));
    result.contents.push(...contents);
  } else if (ref.type === "asset") {
    const assetId = normalizeAssetId(ref.assetId);
    if (assetId) await resolveAsset(api, assetId, result);
    else result.notFound = true;
  } else {
    await resolveCode(api, ref.code.trim(), result);
  }

  result.contents = unique(result.contents);
  return result;
}
