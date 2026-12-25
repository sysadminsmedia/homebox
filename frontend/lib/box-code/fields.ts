/**
 * The pair of HomeBox custom text fields that identifies the container an entry
 * belongs to. Everything here leaves every other custom field alone.
 */
import type { EntityFieldData } from "../api/types/data-contracts";

export const BOX_CODE_FIELD = "Box Code";
export const BOX_RAW_FIELD = "Box Code Raw Value";
/** The server's limit for a custom field's text value. */
export const MAX_FIELD_BYTES = 500;

/** The code a person reads, and the label payload it was scanned from. */
export interface BoxCodePair {
  code: string;
  raw: string;
}

/**
 * A code being edited. `anchor` is the pair it started from (what was stored, or
 * the last scan); `sticky` keeps the anchor's raw value whatever is typed, which
 * is how a label no rule understands gets a readable name.
 */
export interface BoxDraft {
  code: string;
  anchor: BoxCodePair;
  sticky?: boolean;
}

export const normalizeBoxCode = (code: string) => code.trim().replace(/\s+/g, " ").toUpperCase();

export const isManagedName = (name: string) => name === BOX_CODE_FIELD || name === BOX_RAW_FIELD;

export const draftFrom = (pair: BoxCodePair): BoxDraft => ({ code: pair.code, anchor: { ...pair } });

/** The pair a draft stands for. A raw value only stays with the code it was read with. */
export function resolveDraft(draft: BoxDraft): BoxCodePair {
  const code = draft.code.trim();
  const { anchor } = draft;
  if (!code) return { code, raw: anchor.code ? "" : anchor.raw };
  const same = draft.sticky || normalizeBoxCode(code) === normalizeBoxCode(anchor.code);
  return { code, raw: same ? anchor.raw : "" };
}

/** A managed field's value, also when someone made it a number, a checkbox or a date. */
function fieldText(field: EntityFieldData & { timeValue?: unknown }): string {
  if (field.type === "number") return String(field.numberValue);
  if (field.type === "boolean") return String(field.booleanValue);
  if (field.type === "time") return String(field.timeValue ?? "");
  return field.textValue ?? "";
}

/**
 * Takes the pair out of a field list. Exact repeats of it are dropped; a second
 * field of the same name with another value is someone's data and stays in
 * `others`, to be renamed by the next save.
 */
export function splitManaged(fields: EntityFieldData[] | null | undefined) {
  const first = new Map<string, EntityFieldData>();
  const others: EntityFieldData[] = [];
  for (const field of fields ?? []) {
    if (!isManagedName(field.name)) {
      others.push(field);
      continue;
    }
    const seen = first.get(field.name);
    if (!seen) first.set(field.name, field);
    else if (fieldText(seen) !== fieldText(field)) others.push(field);
  }
  const code = first.get(BOX_CODE_FIELD);
  const raw = first.get(BOX_RAW_FIELD);
  return { pair: { code: code ? fieldText(code) : "", raw: raw ? fieldText(raw) : "" }, others };
}

export const readBoxCode = (fields: EntityFieldData[] | null | undefined): BoxCodePair => splitManaged(fields).pair;

// Without an id the server creates the field afresh and deletes the old row, so a
// payload can never aim at a row that an earlier save already removed.
function withoutId(field: EntityFieldData): EntityFieldData {
  const copy: Partial<EntityFieldData> = { ...field };
  delete copy.id;
  return copy as EntityFieldData;
}

const textField = (name: string, textValue: string) =>
  ({ name, type: "text", textValue, numberValue: 0, booleanValue: false }) as EntityFieldData;

/**
 * The full field list for a save: the pair first, then everything else. A second
 * field under a managed name is renamed, so that it cannot become the box code
 * when the first is removed or the server returns it first. `recreate` names
 * further rows to send without an id, because an earlier save replaced them.
 */
export function mergeManaged(
  others: EntityFieldData[],
  pair: BoxCodePair,
  recreate: ReadonlySet<string> = new Set()
): EntityFieldData[] {
  const managed = [
    ...(pair.code ? [textField(BOX_CODE_FIELD, pair.code)] : []),
    ...(pair.raw ? [textField(BOX_RAW_FIELD, pair.raw)] : []),
  ];
  const rest = others.map(f => {
    if (isManagedName(f.name)) return withoutId({ ...f, name: `${f.name} (other)` });
    return recreate.has(f.id) ? withoutId(f) : f;
  });
  return [...managed, ...rest];
}

export const writeBoxCode = (fields: EntityFieldData[] | null | undefined, pair: BoxCodePair) =>
  mergeManaged(splitManaged(fields).others, pair);

export function pairError(pair: BoxCodePair): "too_long" | null {
  const bytes = (value: string) => new TextEncoder().encode(value).length;
  return bytes(pair.code) > MAX_FIELD_BYTES || bytes(pair.raw) > MAX_FIELD_BYTES ? "too_long" : null;
}

/**
 * A template's fields apply unless the request names the same field. A code the
 * user entered must not inherit the label value the template was made with.
 */
export function overrideTemplate(
  fields: EntityFieldData[],
  pair: BoxCodePair,
  templateFields: { name: string }[] | null | undefined
): EntityFieldData[] {
  // The server matches these two by name, so an empty value displaces the template's.
  const inherited = templateFields?.some(f => f.name === BOX_RAW_FIELD);
  if (!pair.code || pair.raw || !inherited) return fields;
  return [...fields, textField(BOX_RAW_FIELD, "")];
}

/**
 * What an edit page sends: its own custom fields plus the drafted pair. A field
 * the user adds or renames to a managed name is refused; `duplicateIds` are the
 * ones that already carried such a name when loaded.
 */
export function editorFields(
  others: EntityFieldData[],
  draft: BoxDraft,
  duplicateIds: ReadonlySet<string>
): { fields: EntityFieldData[]; error?: never } | { fields?: never; error: "reserved_name" | "too_long" } {
  const pair = resolveDraft(draft);
  const error = pairError(pair);
  if (error) return { error };
  if (others.some(f => isManagedName(f.name) && !duplicateIds.has(f.id))) return { error: "reserved_name" };
  // A repeat stays recreated after it is renamed: its loaded id may be gone by now.
  return { fields: mergeManaged(others, pair, duplicateIds) };
}
