import type { Table } from "@tanstack/vue-table";
import type { EntitySummary } from "./api/types/data-contracts";

export type ItemTableMeta = {
  /** Every item matching the current query, while the user has all of them selected, including unlisted pages. */
  allMatching: () => EntitySummary[] | null;
};

export function allMatchingItems(table: Table<EntitySummary>): EntitySummary[] | null {
  return (table.options.meta as ItemTableMeta | undefined)?.allMatching() ?? null;
}

export function getSelectedItems(table: Table<EntitySummary>): EntitySummary[] {
  return allMatchingItems(table) ?? table.getSelectedRowModel().rows.map(row => row.original);
}

/** Drops selected ids that are no longer listed. Returns the same object if there are none. */
export function pruneSelection(selection: Record<string, boolean>, ids: string[]): Record<string, boolean> {
  const listed = new Set(ids);
  const entries = Object.entries(selection);
  const kept = entries.filter(([id]) => listed.has(id));
  return kept.length === entries.length ? selection : Object.fromEntries(kept);
}

export function needsArchiveChange(items: EntitySummary[], archived: boolean): EntitySummary[] {
  return items.filter(item => item.archived !== archived);
}

export function countLocations(items: EntitySummary[]): number {
  return items.filter(item => item.entityType?.isLocation).length;
}

/**
 * Runs one request at a time: SQLite has a single writer, so concurrent mutations contend for the lock.
 * A request fails by returning `error` or by throwing; the rest still run.
 */
export async function runSequentially<T>(
  values: T[],
  fn: (value: T) => Promise<{ error?: unknown }>
): Promise<{ succeeded: number; failed: number }> {
  let failed = 0;
  for (const value of values) {
    try {
      if ((await fn(value)).error) failed++;
    } catch (err) {
      console.error(err);
      failed++;
    }
  }
  return { succeeded: values.length - failed, failed };
}
