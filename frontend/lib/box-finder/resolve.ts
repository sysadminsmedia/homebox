import type { ItemsQuery } from "../api/classes/items";
import type { EntityListResult, EntityOut, EntitySummary } from "../api/types/data-contracts";
import { BOX_RAW_FIELD, readBoxCode } from "../box-code/fields";
import { findBoxEntities, findByCodes } from "../box-code/match";
import {
  assetIdFromInput,
  emptyTarget,
  matchesTarget,
  normalizeAssetId,
  type BoxTarget,
  type LabelContext,
} from "./target";

/** What the user asked to find. */
export type TargetRef =
  { type: "entity"; id: string; name?: string } | { type: "asset"; assetId: string } | { type: "code"; code: string };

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
      getAllValues(field: string): Response<string[]>;
    };
  };
  assets: {
    get(id: string, page?: number, pageSize?: number): Response<{ items: EntitySummary[] }>;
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

/** The places an item may be looked for, most likely first. */
export function originOptions(item: EntityOut, hasChildren: boolean): TargetRef[] {
  const options: TargetRef[] = [];
  const { code } = readBoxCode(item.fields);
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

/** Lists ignore archived entries; children and asset lookups do not. */
function active(entities: EntitySummary[] | undefined): EntitySummary[] {
  return (entities ?? []).filter(entity => !entity.archived);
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

/** How many entries are read at once to learn the label values they record. */
const READ_BATCH = 10;

async function readEntries(api: BoxFinderApi, found: EntitySummary[]): Promise<EntityOut[]> {
  const entries: EntityOut[] = [];
  for (let start = 0; start < found.length; start += READ_BATCH) {
    const batch = found.slice(start, start + READ_BATCH);
    entries.push(...(await Promise.all(batch.map(entry => unwrap(api.items.get(entry.id))))));
  }
  return entries;
}

/** Sorts the recorded label payloads into this box's and everyone else's. */
async function addRecordedLabels(api: BoxFinderApi, target: BoxTarget, entriesRead: boolean, context?: LabelContext) {
  if (target.codes.length === 0) return;
  // Unless the box was looked up by its code, only the container has been read.
  if (!entriesRead) {
    const entries = await readEntries(api, await findByCodes(api.items, target.codes));
    entries.forEach(entry => addLabels(target, entry));
  }
  const recorded = await unwrap(api.items.fields.getAllValues(BOX_RAW_FIELD));
  // Only a value that would otherwise pass for this box needs ruling out.
  const doubtful = (recorded ?? []).filter(
    value => !target.rawValues.includes(value) && matchesTarget(value, target, context)
  );
  for (const raw of doubtful) {
    // The values include archived entries', which must not veto anything.
    const { entries } = await findBoxEntities(api.items, { raw, codes: [] }, "strict");
    if (entries.length > 0) target.otherRawValues.push(raw);
  }
}

/** Records the codes a box's own labels may carry. */
function addLabels(target: BoxTarget, entity: EntityOut) {
  const { code, raw } = readBoxCode(entity.fields);
  if (code && !target.codes.includes(code)) target.codes.push(code);
  if (raw && !target.rawValues.includes(raw)) target.rawValues.push(raw);
}

/** Loads one entity used as a target: its identifiers and what it holds. */
async function expandEntity(api: BoxFinderApi, id: string, target: BoxTarget) {
  const entity = await unwrap(api.items.get(id));
  const isLocation = !!entity.entityType?.isLocation;
  addIdentity(target, entity);

  let contents: EntitySummary[];
  let hasChildren = false;
  if (isLocation) {
    contents = [...active(entity.children), ...(await inLocations(api, [entity.id]))];
  } else {
    const children = await childItems(api, [entity.id]);
    hasChildren = children.length > 0;
    // A child with its own location is stored somewhere else.
    contents = children.filter(child => !child.location);
  }

  // A loose item tagged with a Box Code is in that box, not the box itself.
  if (isLocation || hasChildren) addLabels(target, entity);

  return { entity, contents, isContainer: isLocation || hasChildren };
}

async function resolveAsset(api: BoxFinderApi, assetId: string, result: ResolvedTarget) {
  // -1 asks for every entity with the number; the default stops at 50.
  const items = active((await unwrap(api.assets.get(assetId, -1, -1))).items);
  for (const found of items) {
    const { entity, contents, isContainer } = await expandEntity(api, found.id, result.target);
    result.containers.push(containerRef(entity));
    result.contents.push(...(isContainer ? contents : [found]));
  }
  result.notFound = items.length === 0;
}

/** Returns whether every entry carrying the code was read along the way. */
async function resolveCode(api: BoxFinderApi, code: string, result: ResolvedTarget): Promise<boolean> {
  const found = await findByCodes(api.items, [code]);

  if (found.length === 0) {
    // Only now may the text be an asset ID, so a numeric Box Code never drags
    // in an unrelated asset.
    const assetId = assetIdFromInput(code);
    if (!assetId) {
      result.notFound = true;
      return false;
    }
    await resolveAsset(api, assetId, result);
    // Known to be an asset ID, so the bare text must no longer match as a code.
    if (!result.notFound) result.target.codes = result.target.codes.filter(c => c !== code);
    return false;
  }

  // Every entry records the label the box was scanned with.
  const entries = await readEntries(api, found);
  entries.forEach(entry => addLabels(result.target, entry));

  // Only locations are identified by their own links: an item carrying the code
  // is inside the box, so seeing its label elsewhere is not finding the box.
  const locations = entries.filter(e => e.entityType?.isLocation);
  for (const location of locations) {
    addIdentity(result.target, location);
    result.containers.push(containerRef(location));
    result.contents.push(...active(location.children));
  }
  result.contents.push(
    ...(await inLocations(
      api,
      locations.map(l => l.id)
    ))
  );

  const items = found.filter(e => !e.entityType?.isLocation);
  const children = await childItems(
    api,
    items.map(i => i.id)
  );
  result.containers.push(...items.filter(i => children.some(c => c.parent?.id === i.id)).map(containerRef));
  result.contents.push(...items, ...children.filter(child => !child.location));
  return true;
}

export async function resolveTarget(
  api: BoxFinderApi,
  ref: TargetRef,
  context?: LabelContext
): Promise<ResolvedTarget> {
  const result: ResolvedTarget = { target: targetFromRef(ref), containers: [], contents: [], notFound: false };

  let entriesRead = false;

  if (ref.type === "entity") {
    const { entity, contents } = await expandEntity(api, ref.id, result.target);
    result.containers.push(containerRef(entity));
    result.contents.push(...contents);
  } else if (ref.type === "asset") {
    const assetId = normalizeAssetId(ref.assetId);
    if (assetId) await resolveAsset(api, assetId, result);
    else result.notFound = true;
  } else {
    entriesRead = await resolveCode(api, ref.code.trim(), result);
  }
  await addRecordedLabels(api, result.target, entriesRead, context);

  result.contents = unique(result.contents);
  return result;
}
