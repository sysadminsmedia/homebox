import { parseDateOnly, toDateOnlyString } from "../datelib/dateOnly";

/**
 * dateOrEmpty returns YYYY-MM-DD, or "" when there is no date. Old records
 * write "no date" as a year-1 date, which toDateOnlyString passes through.
 */
export function dateOrEmpty(value: Date | string | null | undefined): string {
  const date = toDateOnlyString(value);
  return date < "1000" ? "" : date;
}

/** Calendar days from one date to another; null if either is not a date. */
export function daysBetween(from: string, to: string): number | null {
  const a = parseDateOnly(from);
  const b = parseDateOnly(to);
  if (!a || !b) return null;
  // UTC has no DST, so every day is the same length.
  const utc = (d: Date) => Date.UTC(d.getFullYear(), d.getMonth(), d.getDate());
  return Math.round((utc(b) - utc(a)) / 86_400_000);
}

/** Milliseconds from now to the next local midnight. */
export function msUntilTomorrow(now: Date): number {
  return new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1).getTime() - now.getTime();
}
