import type { EntityFieldData } from "./api/types/data-contracts";

/** Custom fields an item's product barcode is stored in. */
export const PRODUCT_BARCODE_FIELD = "Product Barcode";
export const PRODUCT_BARCODE_RAW_FIELD = "Product Barcode Raw Value";

export type BarcodeSymbology = "UPC-A" | "EAN-13" | "EAN-8" | "UPC-E";

export type ProductBarcode = {
  /** What the scanner or the user supplied. */
  raw: string;
  /** Canonical digits: a UPC-A and its leading-zero EAN-13 share the 12-digit form. */
  code: string;
  symbology: BarcodeSymbology;
};

function hasValidCheckDigit(digits: string): boolean {
  let sum = 0;
  for (let i = digits.length - 2, weight = 3; i >= 0; i--, weight = 4 - weight) {
    sum += Number(digits[i]) * weight;
  }
  return (10 - (sum % 10)) % 10 === Number(digits[digits.length - 1]);
}

/** The 12-digit UPC-A an 8-digit UPC-E abbreviates, or null. */
export function expandUpcE(digits: string): string | null {
  if (digits.length !== 8 || (digits[0] !== "0" && digits[0] !== "1")) return null;
  const system = digits[0];
  const [a, b, c, d, e, last] = digits.slice(1, 7);
  const check = digits[7];
  if (last === "0" || last === "1" || last === "2") return `${system}${a}${b}${last}0000${c}${d}${e}${check}`;
  if (last === "3") return `${system}${a}${b}${c}00000${d}${e}${check}`;
  if (last === "4") return `${system}${a}${b}${c}${d}00000${e}${check}`;
  return `${system}${a}${b}${c}${d}${e}0000${last}${check}`;
}

/** The 8-digit UPC-E form of a 12-digit UPC-A when representable, or null. */
export function contractUpcE(digits: string): string | null {
  if (digits.length !== 12 || (digits[0] !== "0" && digits[0] !== "1")) return null;
  const system = digits[0];
  const m1 = digits[1]!;
  const m2 = digits[2]!;
  const m3 = digits[3]!;
  const m4 = digits[4]!;
  const m5 = digits[5]!;
  const p1 = digits[6]!;
  const p2 = digits[7]!;
  const p3 = digits[8]!;
  const p4 = digits[9]!;
  const p5 = digits[10]!;
  const check = digits[11]!;
  if ((m3 === "0" || m3 === "1" || m3 === "2") && m4 === "0" && m5 === "0" && p1 === "0" && p2 === "0") {
    return `${system}${m1}${m2}${p3}${p4}${p5}${m3}${check}`;
  }
  if (m4 === "0" && m5 === "0" && p1 === "0" && p2 === "0" && p3 === "0") {
    return `${system}${m1}${m2}${m3}${p4}${p5}3${check}`;
  }
  if (m5 === "0" && p1 === "0" && p2 === "0" && p3 === "0" && p4 === "0") {
    return `${system}${m1}${m2}${m3}${m4}${p5}4${check}`;
  }
  if (p1 === "0" && p2 === "0" && p3 === "0" && p4 === "0" && p5 >= "5" && p5 <= "9") {
    return `${system}${m1}${m2}${m3}${m4}${m5}${p5}${check}`;
  }
  return null;
}

/**
 * Equivalent string representations of a GTIN-like barcode (e.g., 12-digit
 * UPC-A and 13-digit leading-zero EAN-13, plus 8-digit UPC-E when `format`
 * explicitly identifies the symbol as UPC-E). Always includes `value` first.
 */
export function gtinEquivalents(value: string, format?: string): string[] {
  const code = value.trim();
  if (!/^(\d{8}|\d{12,14})$/.test(code)) return [value];
  const symbology = format?.toLowerCase().replace(/[-_\s]/g, "");
  const isUpcE = symbology === "upce";
  const isUpcOrEan13 = !symbology || symbology === "upca" || symbology === "ean13" || isUpcE;

  const forms = new Set<string>([value, code]);
  const addUpcA = (upca: string) => {
    forms.add(upca);
    forms.add(`0${upca}`);
    if (isUpcE) {
      const upce = contractUpcE(upca);
      if (upce) forms.add(upce);
    }
  };
  if (code.length === 8) {
    if (isUpcE) {
      const expanded = expandUpcE(code);
      if (expanded) addUpcA(expanded);
    }
  } else if (isUpcOrEan13 && code.length === 12) {
    addUpcA(code);
  } else if (isUpcOrEan13 && code.length === 13 && code.startsWith("0")) {
    addUpcA(code.slice(1));
  }
  return [...forms];
}

/**
 * Validates a UPC-A, EAN-13, EAN-8 or UPC-E code, check digit included. `format`
 * is the scanner's symbology name; it tells an 8-digit UPC-E from an EAN-8 and
 * recognizes UPC-E values already expanded to 12/13 digits by ZXing-C++.
 */
export function parseProductBarcode(input: string, format?: string): ProductBarcode | null {
  const raw = input.trim();
  const digits = raw.replace(/[\s-]/g, "");
  if (!/^\d+$/.test(digits)) return null;

  if (format?.toLowerCase().replace(/[-_\s]/g, "") === "upce") {
    if (digits.length === 8) {
      const code = expandUpcE(digits);
      return code && hasValidCheckDigit(code) ? { raw, code, symbology: "UPC-E" } : null;
    }
    if ((digits.length === 12 || (digits.length === 13 && digits.startsWith("0"))) && hasValidCheckDigit(digits)) {
      const code = digits.length === 13 ? digits.slice(1) : digits;
      return { raw, code, symbology: "UPC-E" };
    }
    return null;
  }

  if (![8, 12, 13].includes(digits.length) || !hasValidCheckDigit(digits)) return null;
  if (digits.length === 8) return { raw, code: digits, symbology: "EAN-8" };
  if (digits.length === 12) return { raw, code: digits, symbology: "UPC-A" };
  if (digits.startsWith("0")) return { raw, code: digits.slice(1), symbology: "UPC-A" };
  return { raw, code: digits, symbology: "EAN-13" };
}

/** Every exact spelling a canonical code may be stored as. */
export function barcodeVariants(code: string): string[] {
  return code.length === 12 ? [code, `0${code}`] : [code];
}

export function barcodesEquivalent(a: string, b: string): boolean {
  const first = parseProductBarcode(a);
  return first !== null && first.code === parseProductBarcode(b)?.code;
}

export function fieldValue(fields: EntityFieldData[], name: string): string {
  return fields.find(f => f.name === name)?.textValue ?? "";
}

export function newTextField(name: string, textValue: string): EntityFieldData {
  // A null id makes the server create the field.
  return {
    id: null as unknown as string,
    name,
    type: "text",
    textValue,
    numberValue: 0,
    booleanValue: false,
    timeValue: "",
  };
}

/** A copy of `fields` with `name` set, keeping its id and every other field. */
export function upsertTextField(fields: EntityFieldData[], name: string, textValue: string): EntityFieldData[] {
  const text = fields.findIndex(f => f.name === name && f.type === "text");
  const index = text === -1 ? fields.findIndex(f => f.name === name) : text;
  if (index === -1) return [...fields, newTextField(name, textValue)];
  return fields.map((f, i) => (i === index ? { ...f, type: "text", textValue } : f));
}

/** Writes both managed fields; an empty code removes them. */
export function setProductBarcode(fields: EntityFieldData[], code: string, raw: string): EntityFieldData[] {
  if (!code) {
    return fields.filter(f => f.name !== PRODUCT_BARCODE_FIELD && f.name !== PRODUCT_BARCODE_RAW_FIELD);
  }
  return upsertTextField(upsertTextField(fields, PRODUCT_BARCODE_FIELD, code), PRODUCT_BARCODE_RAW_FIELD, raw);
}

export type BarcodeSnapshot = { value: string; raw: string; values: number; raws: number };

/** Copies the managed values, so later in-place edits can be told apart. */
export function snapshotProductBarcode(fields: EntityFieldData[]): BarcodeSnapshot {
  return {
    value: fieldValue(fields, PRODUCT_BARCODE_FIELD),
    raw: fieldValue(fields, PRODUCT_BARCODE_RAW_FIELD),
    values: fields.filter(f => f.name === PRODUCT_BARCODE_FIELD).length,
    raws: fields.filter(f => f.name === PRODUCT_BARCODE_RAW_FIELD).length,
  };
}

/** Whether a managed field was added a second time; only the first one is checked. */
export function hasAddedDuplicate(fields: EntityFieldData[], loaded: BarcodeSnapshot): boolean {
  const now = snapshotProductBarcode(fields);
  return now.values > Math.max(1, loaded.values) || now.raws > Math.max(1, loaded.raws);
}

/**
 * A template's fields apply unless the request names them, so a new item with no
 * barcode says so by sending the template's managed fields empty.
 */
export function displaceTemplateBarcode(
  fields: EntityFieldData[],
  templateFields: { name: string }[] | null | undefined
): EntityFieldData[] {
  const missing = [PRODUCT_BARCODE_FIELD, PRODUCT_BARCODE_RAW_FIELD].filter(
    name => templateFields?.some(f => f.name === name) && !fields.some(f => f.name === name)
  );
  return [...fields, ...missing.map(name => newTextField(name, ""))];
}

/**
 * The fields to save for an edited item, or null when a changed barcode is
 * invalid. An untouched value is left alone, so an old invalid one never blocks
 * a save. `applied` is the last barcode a scan or lookup put in.
 */
export function normalizeProductBarcodeFields(
  fields: EntityFieldData[],
  loaded: BarcodeSnapshot,
  applied: ProductBarcode | null = null
): EntityFieldData[] | null {
  if (hasAddedDuplicate(fields, loaded)) return null;
  const value = fieldValue(fields, PRODUCT_BARCODE_FIELD);
  if (value === loaded.value) {
    // A lookup that was applied and then undone by hand leaves its raw value behind.
    if (!applied || fieldValue(fields, PRODUCT_BARCODE_RAW_FIELD) === loaded.raw) return fields;
    if (loaded.raw) return upsertTextField(fields, PRODUCT_BARCODE_RAW_FIELD, loaded.raw);
    return fields.filter(f => f.name !== PRODUCT_BARCODE_RAW_FIELD && (value || f.name !== PRODUCT_BARCODE_FIELD));
  }
  if (!value.trim()) return setProductBarcode(fields, "", "");

  const parsed = parseProductBarcode(value);
  if (!parsed) return null;

  let raw = parsed.raw;
  if (loaded.raw && parseProductBarcode(loaded.value)?.code === parsed.code) raw = loaded.raw;
  else if (applied?.code === parsed.code) raw = applied.raw;
  return setProductBarcode(fields, parsed.code, raw);
}

/**
 * Brings the managed fields of a form up to date with what a save stored. `sent`
 * is what they held when the save began: a value typed since is kept, under the
 * id the server now has (none makes it create the field). Other fields are left alone.
 */
export function reconcileSavedBarcode(
  current: EntityFieldData[],
  sent: BarcodeSnapshot,
  stored: EntityFieldData[]
): EntityFieldData[] {
  const now = snapshotProductBarcode(current);
  const edited = now.value !== sent.value || now.raw !== sent.raw;

  let next = current;
  for (const name of [PRODUCT_BARCODE_FIELD, PRODUCT_BARCODE_RAW_FIELD]) {
    const field = next.find(f => f.name === name);
    const saved = stored.find(f => f.name === name);
    if (edited) {
      // The save may have deleted or replaced the row this id named.
      next = next.map(f => (f === field ? { ...f, id: saved?.id ?? (null as unknown as string) } : f));
    } else if (!saved) next = next.filter(f => f !== field);
    else if (!field) next = [...next, saved];
    else next = next.map(f => (f === field ? { ...f, id: saved.id, textValue: saved.textValue } : f));
  }
  return next;
}
