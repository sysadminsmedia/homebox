/** Finds the entries that belong to a box, according to the chosen matching mode. */
import type { ItemsQuery } from "../api/classes/items";
import type { EntityFieldData, EntitySummary } from "../api/types/data-contracts";
import { gtinEquivalents } from "../product-barcode";
import { BOX_CODE_FIELD, BOX_RAW_FIELD, normalizeBoxCode, readBoxCode } from "./fields";

export const MATCHING_MODES = ["compatible", "strict", "code"] as const;
export type MatchingMode = (typeof MATCHING_MODES)[number];

/** How many raw matches are read at once to learn which box codes they carry. */
const READ_BATCH = 10;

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

/** Entries whose box code is one of these, however it was capitalised, spaced, or GTIN-expanded. */
export async function findByCodes(api: BoxApi, codes: string[], format?: string): Promise<EntitySummary[]> {
  const wanted = new Set(
    codes
      .flatMap(code => gtinEquivalents(code, format))
      .map(normalizeBoxCode)
      .filter(Boolean)
  );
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

export interface BoxMatch {
  entries: EntitySummary[];
  /** The box codes of what was found, to name the box by. */
  codes: string[];
}

/** The box codes these entries carry, or `fallback` when they have none. */
async function storedCodes(api: BoxApi, entries: EntitySummary[], fallback: string[]): Promise<string[]> {
  const codes = new Map<string, string>();
  // Every one of them: a code skipped here would leave its entries out of the box.
  for (let start = 0; start < entries.length; start += READ_BATCH) {
    const read = await Promise.all(entries.slice(start, start + READ_BATCH).map(e => unwrap(api.get(e.id))));
    for (const { fields } of read) {
      const { code } = readBoxCode(fields);
      if (code) codes.set(normalizeBoxCode(code), code);
    }
  }
  return codes.size ? [...codes.values()] : fallback;
}

/**
 * The entries a scanned label stands for. A raw value decides what the label
 * means before a box code does; in compatible mode the rest of that box, whose
 * codes were typed rather than scanned, then comes along.
 */
export async function findBoxEntities(
  api: BoxApi,
  { raw, codes, format }: { raw: string; codes: string[]; format?: string },
  mode: MatchingMode
): Promise<BoxMatch> {
  const byCode = async () => ({ entries: await findByCodes(api, codes, format), codes });
  if (mode === "code") return byCode();
  const rawFields = gtinEquivalents(raw, format).map(value => `${BOX_RAW_FIELD}=${value}`);
  const hits = await byFields(api, rawFields);
  if (!hits.length) return mode === "strict" ? { entries: hits, codes } : byCode();

  const stored = await storedCodes(api, hits, codes);
  if (mode === "strict") return { entries: hits, codes: stored };
  return { entries: unique([...hits, ...(await findByCodes(api, stored, format))]), codes: stored };
}
