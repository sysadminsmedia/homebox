import type { ItemsQuery } from "../api/classes/items";

export const RECENT_MODES = ["added", "modified", "archived"] as const;
export type RecentMode = (typeof RECENT_MODES)[number];

export function recentQuery(mode: RecentMode): ItemsQuery {
  return {
    page: 1,
    pageSize: 5,
    orderDirection: "desc",
    // There is no archive time; the last change stands in for it.
    orderBy: mode === "added" ? "createdAt" : "updatedAt",
    ...(mode === "archived" ? { onlyArchived: true } : {}),
  };
}
