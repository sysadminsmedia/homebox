/** Labels waiting to be printed, and what can be done with the list. */

export interface QueueEntry {
  id: string;
  templateId: string;
  kind: "item" | "location";
  entityId: string;
  name: string;
  copies: number;
}

export type NewEntry = Omit<QueueEntry, "id">;

export interface WidthGroup {
  tapeMm: number;
  entries: QueueEntry[];
  labels: number;
}

const MAX_COPIES = 100;

export const clampCopies = (copies: number) => Math.max(1, Math.min(MAX_COPIES, Math.trunc(copies) || 1));

const sameLabel = (a: NewEntry, b: NewEntry) =>
  a.templateId === b.templateId && a.kind === b.kind && a.entityId === b.entityId;

/** What was stored, without anything that is not an entry. */
export function sanitize(raw: unknown): QueueEntry[] {
  if (!Array.isArray(raw)) return [];
  const seen = new Set<string>();
  const entries = raw.filter(
    (e): e is QueueEntry =>
      !!e &&
      [e.id, e.templateId, e.entityId, e.name].every(value => typeof value === "string") &&
      (e.kind === "item" || e.kind === "location") &&
      Number.isInteger(e.copies) &&
      e.copies >= 1 &&
      e.copies <= MAX_COPIES
  );
  // Confirmations are by id, so two entries cannot share one.
  return entries.filter(e => e.id !== "" && !seen.has(e.id) && !!seen.add(e.id));
}

export function addEntries(queue: QueueEntry[], added: NewEntry[], newId: () => string): QueueEntry[] {
  const result = [...queue];
  for (const entry of added) {
    const index = result.findIndex(existing => sameLabel(existing, entry));
    const existing = result[index];
    if (existing) result[index] = { ...existing, copies: clampCopies(existing.copies + entry.copies) };
    else result.push({ ...entry, id: newId(), copies: clampCopies(entry.copies) });
  }
  return result;
}

export function setCopies(queue: QueueEntry[], id: string, copies: number): QueueEntry[] {
  return queue.map(e => (e.id === id ? { ...e, copies: clampCopies(copies) } : e));
}

/** One printed label: take a copy off, and the entry with the last one. */
export function consumeCopy(queue: QueueEntry[], id: string): QueueEntry[] {
  return queue.flatMap(e => {
    if (e.id !== id) return [e];
    return e.copies > 1 ? [{ ...e, copies: e.copies - 1 }] : [];
  });
}

export function groupByWidth(
  queue: QueueEntry[],
  tapeMmOf: (templateId: string) => number | undefined
): { groups: WidthGroup[]; unprintable: QueueEntry[] } {
  const byWidth = new Map<number, WidthGroup>();
  const unprintable: QueueEntry[] = [];
  for (const entry of queue) {
    const tapeMm = tapeMmOf(entry.templateId);
    if (!tapeMm) {
      unprintable.push(entry);
      continue;
    }
    const group = byWidth.get(tapeMm) ?? { tapeMm, entries: [], labels: 0 };
    group.entries.push(entry);
    group.labels += entry.copies;
    byWidth.set(tapeMm, group);
  }
  return { groups: [...byWidth.values()].sort((a, b) => a.tapeMm - b.tapeMm), unprintable };
}

/** The height a label must have to print on a tape preset of this printable height. */
export const tapeDots = (heightMm: number) => Math.floor((heightMm * 180) / 25.4);
