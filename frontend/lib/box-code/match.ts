/** Finds the entries that belong to a box, according to the chosen matching mode. */
import type { ItemsQuery } from "../api/classes/items";
import type { EntityFieldData, EntitySummary } from "../api/types/data-contracts";
import { BOX_CODE_FIELD, BOX_RAW_FIELD, normalizeBoxCode, readBoxCode } from "./fields";

export const MATCHING_MODES = ["compatible", "strict", "code"] as const;
export type MatchingMode = (typeof MATCHING_MODES)[number];

/** How many raw matches are read to learn which box codes they carry. */
const MAX_HITS_READ = 10;

type Result<T> = Promise<{ data: T; error: unknown }>;

export interface BoxApi {
  getAll(q: ItemsQuery): Result<{ items: EntitySummary[] }>;
  get(id: string): Result<{ fields?: EntityFieldData[] | null }>;
  fields: { getAllValues(name: string): Result<string[]> };
}

async function unwrap<T>(request: Result<T>): Promise<T> {
  const { data, error } = await request;
  if (error) throw new Error("box code lookup failed");
  return data;
}

const unique = (entries: EntitySummary[]) => [...new Map(entries.map(e => [e.id, e])).values()];

/** Items and locations carrying any of these "Name=value" fields. */
async function byFields(api: BoxApi, fields: string[]) {
  // The server lists items unless asked for locations.
  const results = await Promise.all([unwrap(api.getAll({ fields })), unwrap(api.getAll({ fields, isLocation: true }))]);
  return unique(results.flatMap(r => r.items ?? []));
}

/** Entries whose box code is one of these, however it was capitalised or spaced. */
export async function findByCodes(api: BoxApi, codes: string[]): Promise<EntitySummary[]> {
  const wanted = new Set(codes.map(normalizeBoxCode).filter(Boolean));
  if (!wanted.size) return [];
  const stored = await unwrap(api.fields.getAllValues(BOX_CODE_FIELD));
  const values = (stored ?? []).filter(v => wanted.has(normalizeBoxCode(v)));
  return values.length
    ? byFields(
        api,
        values.map(v => `${BOX_CODE_FIELD}=${v}`)
      )
    : [];
}

/**
 * The entries a scanned label stands for. A raw value decides what the label
 * means before a box code does; in compatible mode the rest of that box, whose
 * codes were typed rather than scanned, then comes along.
 */
export async function findBoxEntities(
  api: BoxApi,
  { raw, codes }: { raw: string; codes: string[] },
  mode: MatchingMode
): Promise<EntitySummary[]> {
  if (mode === "code") return findByCodes(api, codes);
  const hits = await byFields(api, [`${BOX_RAW_FIELD}=${raw}`]);
  if (mode === "strict") return hits;
  if (!hits.length) return findByCodes(api, codes);

  const read = await Promise.all(hits.slice(0, MAX_HITS_READ).map(h => unwrap(api.get(h.id))));
  const stored = read.map(e => readBoxCode(e.fields).code).filter(Boolean);
  const box = await findByCodes(api, stored.length ? stored : codes);
  return unique([...hits, ...box]);
}
