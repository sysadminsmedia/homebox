import type { EntityFieldData } from "~~/lib/api/types/data-contracts";
import { NEW_FIELD_ID } from "./mapEdit";
import { fieldNumber, type HasFields } from "./mapFields";

/** The custom field that keeps where an entity sits among its siblings: shelves in a rack, bins on a shelf. */
export const ORDER_FIELD = "layout_order";

/** An entity's place among its siblings; 0 when it has none, so unordered siblings fall back to name order. */
export function orderOf(entity: HasFields): number {
  return fieldNumber(entity, ORDER_FIELD) ?? 0;
}

/** Siblings in their order, then by name among equals. */
export function sortByOrder<T extends { name: string; order: number }>(rows: T[]): T[] {
  return rows.slice().sort((a, b) => a.order - b.order || a.name.localeCompare(b.name));
}

/** The fields with the order written in; every other field is left as it was. */
export function withOrderField(fields: EntityFieldData[], order: number): EntityFieldData[] {
  const written = {
    booleanValue: false,
    id: NEW_FIELD_ID,
    name: ORDER_FIELD,
    type: "number",
    numberValue: order,
    textValue: String(order),
  } as EntityFieldData;
  const had = fields.find(f => f.name === ORDER_FIELD);
  return had ? fields.map(f => (f === had ? { ...had, ...written, id: had.id } : f)) : [...fields, written];
}

/** The siblings whose stored order is not their place in `ids`, with the place to write. */
export function orderChanges(ids: string[], stored: Record<string, number>): { id: string; order: number }[] {
  return ids.flatMap((id, order) => (stored[id] === order ? [] : [{ id, order }]));
}
