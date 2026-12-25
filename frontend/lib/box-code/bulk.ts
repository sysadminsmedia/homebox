/** Sets or removes the box code of many entries without touching anything else. */
import type { ItemsQuery } from "../api/classes/items";
import type { EntityOut, EntitySummary, EntityUpdate } from "../api/types/data-contracts";
import { normalizeBoxCode, readBoxCode, resolveDraft, writeBoxCode, type BoxCodePair, type BoxDraft } from "./fields";

/** `fromCache` marks an offline copy, which is not safe to decide a write by. */
type Result<T> = Promise<{ data: T; error: unknown; fromCache?: boolean }>;

export interface BulkApi {
  get(id: string): Result<EntityOut>;
  getAll(q: ItemsQuery): Result<{ items: EntitySummary[] }>;
  update(id: string, item: EntityUpdate): Result<unknown>;
}

/** An entry as the update endpoint wants it back, unchanged. */
export function toEntityUpdate(item: EntityOut): EntityUpdate {
  return {
    ...item,
    parentId: item.parent?.id ?? null,
    // Only set when the entry has a location of its own.
    locationId: item.locationId ?? null,
    entityTypeId: item.entityType?.id,
    tagIds: item.tags?.map(t => t.id) ?? [],
    fields: item.fields ?? [],
  };
}

export type BulkChange = { remove: true } | { remove?: false; draft: BoxDraft };

/** The pair an entry should get, or null when it has it already. */
export function plannedPair(current: BoxCodePair, change: BulkChange): BoxCodePair | null {
  let next: BoxCodePair = { code: "", raw: "" };
  if (!change.remove) {
    const drafted = resolveDraft(change.draft);
    if (!drafted.code) return null;
    // Without a scan each entry keeps the label it was given, as long as the code stays.
    const kept = normalizeBoxCode(drafted.code) === normalizeBoxCode(current.code) ? current.raw : "";
    next = { code: drafted.code, raw: drafted.raw || kept };
  }
  return next.code === current.code && next.raw === current.raw ? null : next;
}

/**
 * Saving an entry that syncs its children's locations clears the ones they set
 * for themselves. Says whether that would lose anything.
 */
async function wouldMoveChildren(api: BulkApi, item: EntityOut): Promise<boolean> {
  if (!item.syncChildEntityLocations) return false;
  const query = { parentItemIds: [item.id], includeArchived: true };
  const results = await Promise.all([api.getAll(query), api.getAll({ ...query, isLocation: true })]);
  if (results.some(r => r.fromCache)) throw new Error("children are only known from the cache");
  return results.some(r => r.error || (r.data.items ?? []).some(child => !!child.location));
}

export interface BulkResult {
  updated: number;
  failed: string[];
  skipped: string[];
}

export async function applyBoxCode(
  api: BulkApi,
  entries: { id: string; name: string }[],
  change: BulkChange
): Promise<BulkResult> {
  const result: BulkResult = { updated: 0, failed: [], skipped: [] };
  // One at a time: concurrent writes contend for the database.
  for (const { id, name } of entries) {
    try {
      const { data, error, fromCache } = await api.get(id);
      if (error || fromCache) {
        result.failed.push(name);
        continue;
      }
      const pair = plannedPair(readBoxCode(data.fields), change);
      if (!pair) continue;
      if (await wouldMoveChildren(api, data)) {
        result.skipped.push(name);
        continue;
      }
      const saved = await api.update(id, { ...toEntityUpdate(data), fields: writeBoxCode(data.fields, pair) });
      if (saved.error) result.failed.push(name);
      else result.updated++;
    } catch {
      result.failed.push(name);
    }
  }
  return result;
}
