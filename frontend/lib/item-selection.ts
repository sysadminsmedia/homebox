import type { Table } from "@tanstack/vue-table";
import type { EntitySummary } from "./api/types/data-contracts";

export type ItemTableMeta = {
  /** Every item matching the current query, while the user has all of them selected, including unlisted pages. */
  allMatching: () => EntitySummary[] | null;
  /** Whether results are still loading, so the selection is not what the user asked for or can see. */
  selectionPending?: () => boolean;
};

export function allMatchingItems(table: Table<EntitySummary>): EntitySummary[] | null {
  return (table.options.meta as ItemTableMeta | undefined)?.allMatching() ?? null;
}

export function getSelectedItems(table: Table<EntitySummary>): EntitySummary[] {
  return allMatchingItems(table) ?? table.getSelectedRowModel().rows.map(row => row.original);
}

export function isSelectionPending(table: Table<EntitySummary>): boolean {
  return (table.options.meta as ItemTableMeta | undefined)?.selectionPending?.() ?? false;
}

/** Whether the selection reaches entries the user can't see on the listed page. */
export function spansPages(table: Table<EntitySummary>): boolean {
  if (allMatchingItems(table) !== null) return true;
  const listed = new Set(table.getRowModel().rows.map(row => row.id));
  return table.getSelectedRowModel().rows.some(row => !listed.has(row.id));
}

/** Whether freshly loaded results still agree with the listed page and total. */
export function matchesListing(results: EntitySummary[], listed: EntitySummary[], total: number): boolean {
  const ids = new Set(results.map(item => item.id));
  return results.length === total && listed.every(item => ids.has(item.id));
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
