import { describe, expect, it } from "vitest";

import {
  barcodesEquivalent,
  barcodeVariants,
  contractUpcE,
  displaceTemplateBarcode,
  expandUpcE,
  fieldValue,
  gtinEquivalents,
  newTextField,
  normalizeProductBarcodeFields,
  parseProductBarcode,
  PRODUCT_BARCODE_FIELD,
  PRODUCT_BARCODE_RAW_FIELD,
  reconcileSavedBarcode,
  setProductBarcode,
  snapshotProductBarcode,
  upsertTextField,
} from "./product-barcode";

const A = "036000291452";
const B = "4006381333931";
const C = "96385074";

describe("parseProductBarcode", () => {
  it("accepts UPC-A, EAN-13 and EAN-8 with a valid check digit", () => {
    expect(parseProductBarcode(A)).toEqual({
      raw: A,
      code: A,
      symbology: "UPC-A",
    });
    expect(parseProductBarcode(B)?.symbology).toBe("EAN-13");
    expect(parseProductBarcode(C)?.symbology).toBe("EAN-8");
  });

  it("rejects a bad check digit, other lengths and non-digits", () => {
    for (const bad of ["036000291453", "4006381333932", "96385075", "12345", "abc", "", "602508888073"]) {
      expect(parseProductBarcode(bad)).toBeNull();
    }
  });

  it("collapses a leading-zero EAN-13 to UPC-A and keeps the raw value", () => {
    expect(parseProductBarcode(` 0 ${A} `)).toEqual({
      raw: `0 ${A}`,
      code: A,
      symbology: "UPC-A",
    });
    expect(barcodesEquivalent(A, `0${A}`)).toBe(true);
    expect(barcodesEquivalent(A, B)).toBe(false);
    expect(barcodeVariants(A)).toEqual([A, `0${A}`]);
    expect(barcodeVariants(B)).toEqual([B]);
    expect(barcodeVariants(C)).toEqual([C]);
  });

  it("expands 8-digit UPC-E and accepts already-expanded 12/13-digit UPC-E from zxing-wasm", () => {
    expect(parseProductBarcode("04252614", "UPC_E")).toEqual({
      raw: "04252614",
      code: "042100005264",
      symbology: "UPC-E",
    });
    expect(parseProductBarcode("0042100005264", "UPCE")).toEqual({
      raw: "0042100005264",
      code: "042100005264",
      symbology: "UPC-E",
    });
    expect(parseProductBarcode("042100005264", "UPCE")).toEqual({
      raw: "042100005264",
      code: "042100005264",
      symbology: "UPC-E",
    });
    expect(parseProductBarcode("04252615", "UPC-E")).toBeNull();
    expect(parseProductBarcode("0042100005265", "UPCE")).toBeNull();
  });

  it("round-trips UPC-E expansion/contraction and respects symbology in GTIN equivalents", () => {
    for (const upce of ["04252614", "01234538", "01234545", "01234569"]) {
      const expanded = expandUpcE(upce)!;
      expect(contractUpcE(expanded)).toBe(upce);
    }
    // UPCE format includes 13-digit, 12-digit, and 8-digit forms.
    expect(gtinEquivalents("0042100005264", "UPCE")).toEqual(
      expect.arrayContaining(["0042100005264", "042100005264", "04252614"])
    );
    expect(gtinEquivalents("04252614", "UPCE")).toEqual(
      expect.arrayContaining(["04252614", "042100005264", "0042100005264"])
    );
    // EAN-8 or untyped 8-digit values are never expanded as UPC-E.
    expect(gtinEquivalents("12345670", "EAN8")).toEqual(["12345670"]);
    expect(gtinEquivalents("12345670")).toEqual(["12345670"]);
    // UPC-A equates 12-digit and leading-zero 13-digit without contracting to an 8-digit EAN-8.
    expect(gtinEquivalents("042100005264", "UPCA")).toEqual(["042100005264", "0042100005264"]);
    expect(gtinEquivalents("BOX-12")).toEqual(["BOX-12"]);
  });
});

describe("managed fields", () => {
  const other = { ...newTextField("Colour", "red"), id: "1" };

  it("adds, updates and removes both fields without touching others", () => {
    const added = setProductBarcode([other], A, `0${A}`);
    expect(added).toHaveLength(3);
    expect(added[0]).toBe(other);
    expect(fieldValue(added, PRODUCT_BARCODE_FIELD)).toBe(A);
    expect(fieldValue(added, PRODUCT_BARCODE_RAW_FIELD)).toBe(`0${A}`);

    const withIds = added.map((f, i) => ({ ...f, id: String(i + 1) }));
    const updated = setProductBarcode(withIds, B, B);
    expect(updated.map(f => f.id)).toEqual(["1", "2", "3"]);
    expect(setProductBarcode(updated, "", "")).toEqual([other]);
  });

  const loadedFields = setProductBarcode([other], A, `0${A}`);
  const loaded = snapshotProductBarcode(loadedFields);
  const save = (value: string, applied: ReturnType<typeof parseProductBarcode> = null) => {
    const fields = upsertTextField(loadedFields, PRODUCT_BARCODE_FIELD, value);
    return normalizeProductBarcodeFields(fields, loaded, applied);
  };
  const raw = (fields: ReturnType<typeof save>) => fieldValue(fields ?? [], PRODUCT_BARCODE_RAW_FIELD);

  it("leaves an untouched value alone, even an invalid one", () => {
    const legacy = setProductBarcode([], "not-a-code", "x");
    expect(normalizeProductBarcodeFields(legacy, snapshotProductBarcode(legacy))).toBe(legacy);
  });

  it("restores the stored raw value when an applied lookup is undone", () => {
    const applied = parseProductBarcode("4006381333931")!;
    const stored = setProductBarcode([], "036000291452", "0036000291452");
    const scanned = setProductBarcode(stored, applied.code, applied.raw);
    const undone = upsertTextField(scanned, PRODUCT_BARCODE_FIELD, "036000291452");
    expect(normalizeProductBarcodeFields(undone, snapshotProductBarcode(stored), applied)).toEqual(stored);

    const cleared = upsertTextField(setProductBarcode([], applied.code, applied.raw), PRODUCT_BARCODE_FIELD, "");
    expect(normalizeProductBarcodeFields(cleared, snapshotProductBarcode([]), applied)).toEqual([]);
  });

  it("refuses a second managed field", () => {
    const stored = setProductBarcode([], "036000291452", "036000291452");
    const doubled = [...stored, newTextField(PRODUCT_BARCODE_FIELD, "nonsense")];
    expect(normalizeProductBarcodeFields(doubled, snapshotProductBarcode(stored))).toBeNull();
    // One that was stored that way already does not block a save.
    expect(normalizeProductBarcodeFields(doubled, snapshotProductBarcode(doubled))).toBe(doubled);
  });

  it("displaces a template's barcode only when the item has none", () => {
    const template = [{ name: PRODUCT_BARCODE_FIELD }];
    expect(displaceTemplateBarcode([], template).map(f => [f.name, f.textValue])).toEqual([
      [PRODUCT_BARCODE_FIELD, ""],
    ]);
    const own = setProductBarcode([], "036000291452", "036000291452");
    expect(displaceTemplateBarcode(own, template)).toEqual(own);
  });

  it("refuses a changed invalid value and drops a cleared one", () => {
    expect(save("123")).toBeNull();
    expect(save("")).toEqual([other]);
  });

  it("canonicalises a typed value and keeps what was typed as raw", () => {
    const saved = save("400638 1333931")!;
    expect(fieldValue(saved, PRODUCT_BARCODE_FIELD)).toBe(B);
    expect(raw(saved)).toBe("400638 1333931");
  });

  it("keeps the original raw value for an equivalent code", () => {
    expect(raw(save(` ${A}`))).toBe(`0${A}`);
  });

  it("does not attach a stale scan to a later edit", () => {
    const scanned = parseProductBarcode(B);
    expect(raw(save(B, { ...scanned!, raw: "scan of B" }))).toBe("scan of B");
    expect(raw(save(C, { ...scanned!, raw: "scan of B" }))).toBe(C);
  });
});

describe("reconcileSavedBarcode", () => {
  const stored = setProductBarcode([], "036000291452", "0 36000 29145 2").map(f => ({ ...f, id: `id-${f.name}` }));
  const typed = upsertTextField([newTextField("Note", "old")], PRODUCT_BARCODE_FIELD, "0 36000 29145 2");

  it("takes the stored values and keeps newer edits to other fields", () => {
    const edited = upsertTextField(typed, "Note", "new");
    const next = reconcileSavedBarcode(edited, snapshotProductBarcode(typed), stored);
    expect(next.map(f => [f.name, f.textValue])).toEqual([
      ["Note", "new"],
      [PRODUCT_BARCODE_FIELD, "036000291452"],
      [PRODUCT_BARCODE_RAW_FIELD, "0 36000 29145 2"],
    ]);
  });

  it("keeps a barcode typed during the save, under the stored row's id", () => {
    const newer = upsertTextField(typed, PRODUCT_BARCODE_FIELD, "4006381333931");
    const next = reconcileSavedBarcode(newer, snapshotProductBarcode(typed), stored);
    expect(next.find(f => f.name === PRODUCT_BARCODE_FIELD)).toMatchObject({
      id: `id-${PRODUCT_BARCODE_FIELD}`,
      textValue: "4006381333931",
    });
  });

  it("forgets the id of a row the save deleted, so the replacement is created", () => {
    const old = setProductBarcode([], "036000291452", "036000291452").map(f => ({ ...f, id: `id-${f.name}` }));
    const cleared = upsertTextField(old, PRODUCT_BARCODE_FIELD, "");
    const replaced = upsertTextField(cleared, PRODUCT_BARCODE_FIELD, "4006381333931");
    const next = reconcileSavedBarcode(replaced, snapshotProductBarcode(cleared), []);
    expect(next.map(f => f.id)).toEqual([null, null]);
  });
});
