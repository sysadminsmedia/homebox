import type { BarcodeProduct, EntityFieldData } from "./api/types/data-contracts";
import {
  barcodesEquivalent,
  PRODUCT_BARCODE_FIELD,
  PRODUCT_BARCODE_RAW_FIELD,
  newTextField,
  setProductBarcode,
  type ProductBarcode,
} from "./product-barcode";
import { isManagedName } from "./box-code/fields";

export const TEXT_KEYS = ["name", "description", "manufacturer", "modelNumber"] as const;
export type TextKey = (typeof TEXT_KEYS)[number];

/** The server limits are in UTF-8 bytes, not characters. */
function truncate(value: string, maxBytes: number): string {
  const encoder = new TextEncoder();
  let bytes = 0;
  let end = 0;
  for (const char of value) {
    bytes += encoder.encode(char).length;
    if (bytes > maxBytes) break;
    end += char.length;
  }
  return value.slice(0, end);
}

const MAX_FIELD_BYTES = 500;

const MAX_LENGTH: Record<TextKey, number> = {
  name: 255,
  description: 1000,
  manufacturer: 255,
  modelNumber: 255,
};

function productValue(product: BarcodeProduct, key: TextKey): string {
  const value = key === "name" || key === "description" ? product.item[key] : product[key];
  return truncate(value ?? "", MAX_LENGTH[key]);
}

/** Provider extras, never allowed to write the managed barcode or box code fields. */
function productFields(product: BarcodeProduct): EntityFieldData[] {
  return (product.fields ?? [])
    .filter(f => f.name !== PRODUCT_BARCODE_FIELD && f.name !== PRODUCT_BARCODE_RAW_FIELD && !isManagedName(f.name))
    .map(f => ({ ...f, textValue: truncate(f.textValue ?? "", MAX_FIELD_BYTES) }));
}

export type ImportForm = Record<TextKey, string> & {
  fields: EntityFieldData[];
};

/** What a template or an earlier import wrote, as opposed to what the user did. */
export type AutoFilled = Partial<Record<TextKey, string>> & {
  fields?: EntityFieldData[];
  /** The values a product wrote: unlike a template default, they leave with it. */
  imported?: Partial<Record<TextKey, string>>;
};

const sameField = (a: EntityFieldData, b: EntityFieldData) =>
  a.name === b.name && a.type === b.type && a.textValue === b.textValue;

/** Fills only blank fields: empty, or still holding what was filled automatically. */
export function mergeBlankOnly(
  form: ImportForm,
  product: BarcodeProduct,
  auto: AutoFilled = {}
): { form: ImportForm; auto: AutoFilled } {
  const next: ImportForm = { ...form };
  const filled: AutoFilled = {};
  const imported: Partial<Record<TextKey, string>> = {};

  for (const key of TEXT_KEYS) {
    const blank = !form[key].trim() || form[key] === auto[key];
    if (!blank) continue;
    const value = productValue(product, key);
    // Keep a template default when the product has nothing to offer.
    if (!value && form[key].trim() && form[key] !== auto.imported?.[key]) {
      filled[key] = form[key];
      continue;
    }
    next[key] = value;
    filled[key] = value;
    if (value) imported[key] = value;
  }

  const kept = form.fields.filter(f => !auto.fields?.some(a => sameField(a, f)));
  const added = productFields(product).filter(f => !kept.some(k => k.name === f.name));
  next.fields = [...kept, ...added];
  filled.fields = added;
  filled.imported = imported;

  return { form: next, auto: filled };
}

export type DiffRow = {
  id: string;
  kind: "text" | "barcode" | "field";
  /** The item key for "text", the field name for "field". */
  key: string;
  current: string;
  next: string;
  /** Pre-ticked only where nothing would be overwritten. */
  selected: boolean;
  /** For "field": every value the product has under this name. */
  values?: string[];
};

export type DiffCurrent = Record<TextKey, string | null | undefined> & {
  barcode: string;
  fields: EntityFieldData[];
};

export function diffProduct(current: DiffCurrent, product: BarcodeProduct | null, barcode: ProductBarcode): DiffRow[] {
  const rows: DiffRow[] = [];
  const add = (row: Omit<DiffRow, "selected">) => rows.push({ ...row, selected: !row.current.trim() });

  if (!barcodesEquivalent(current.barcode, barcode.code)) {
    add({
      id: "barcode",
      kind: "barcode",
      key: "barcode",
      current: current.barcode,
      next: barcode.code,
    });
  }
  if (!product) return rows;

  for (const key of TEXT_KEYS) {
    const next = productValue(product, key);
    const value = current[key] ?? "";
    if (next && next !== value) add({ id: key, kind: "text", key, current: value, next });
  }

  // Identifiers repeat under one name (two sides of a record), so a name is one choice.
  const named = new Map<string, string[]>();
  for (const field of productFields(product)) {
    if (field.textValue) named.set(field.name, [...(named.get(field.name) ?? []), field.textValue]);
  }
  for (const [name, values] of named) {
    const existing = current.fields.filter(f => f.name === name);
    const texts = existing.filter(f => f.type === "text");
    // A same-named number or boolean is the user's own field: never turned into text.
    if (existing.length && !texts.length) continue;
    const have = texts.map(f => f.textValue).filter(Boolean);
    if (JSON.stringify([...have].sort()) === JSON.stringify([...values].sort())) continue;
    add({ id: `field:${name}`, kind: "field", key: name, current: have.join("; "), next: values.join("; "), values });
  }
  return rows;
}

/** Gives the text fields called `name` exactly these values, reusing their ids. */
function replaceTextFields(fields: EntityFieldData[], name: string, values: string[]): EntityFieldData[] {
  let used = 0;
  const kept = fields.flatMap(f => {
    if (f.name !== name || f.type !== "text") return [f];
    return used < values.length ? [{ ...f, textValue: values[used++]! }] : [];
  });
  return [...kept, ...values.slice(used).map(value => newTextField(name, value))];
}

/** Applies the ticked rows to the item, leaving everything else as it is. */
export function applyDiff<T extends Record<TextKey, string> & { fields: EntityFieldData[] }>(
  item: T,
  rows: DiffRow[],
  barcode: ProductBarcode
): T {
  const next: T = { ...item };
  for (const row of rows) {
    if (!row.selected) continue;
    if (row.kind === "text") (next as Record<TextKey, string>)[row.key as TextKey] = row.next;
    else if (row.kind === "barcode") next.fields = setProductBarcode(next.fields, barcode.code, barcode.raw);
    else next.fields = replaceTextFields(next.fields, row.key, row.values ?? [row.next]);
  }
  return next;
}
