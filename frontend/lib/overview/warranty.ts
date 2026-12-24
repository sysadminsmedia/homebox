import type { CoverageItem } from "../api/types/data-contracts";
import { dateOrEmpty, daysBetween } from "./dates";

export const WARRANTY_KINDS = ["expiring", "active", "lifetime", "expired"] as const;
export type WarrantyKind = (typeof WARRANTY_KINDS)[number];

export type WarrantyStatus = { kind: WarrantyKind; days: number | null };
export type WarrantyRow = WarrantyStatus & { item: CoverageItem; expires: string };

/** A warranty is valid through its expiry date. Null means no warranty. */
export function warrantyStatus(item: CoverageItem, today: string, windowDays: number): WarrantyStatus | null {
  if (item.lifetimeWarranty) return { kind: "lifetime", days: null };
  const days = daysBetween(today, dateOrEmpty(item.warrantyExpires));
  if (days === null) return null;
  if (days < 0) return { kind: "expired", days };
  return { kind: days <= windowDays ? "expiring" : "active", days };
}

export function groupWarranties(
  items: CoverageItem[],
  today: string,
  windowDays: number
): Record<WarrantyKind, WarrantyRow[]> {
  const groups: Record<WarrantyKind, WarrantyRow[]> = { expiring: [], active: [], lifetime: [], expired: [] };
  for (const item of items) {
    const status = warrantyStatus(item, today, windowDays);
    if (status) groups[status.kind].push({ ...status, item, expires: dateOrEmpty(item.warrantyExpires) });
  }

  const byName = (a: WarrantyRow, b: WarrantyRow) => a.item.name.localeCompare(b.item.name);
  const soonest = (a: WarrantyRow, b: WarrantyRow) => a.days! - b.days! || byName(a, b);
  groups.expiring.sort(soonest);
  groups.active.sort(soonest);
  groups.lifetime.sort(byName);
  groups.expired.sort((a, b) => b.days! - a.days! || byName(a, b));
  return groups;
}
