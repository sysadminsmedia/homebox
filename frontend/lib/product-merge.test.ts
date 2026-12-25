import { describe, expect, it } from "vitest";

import type { BarcodeProduct } from "./api/types/data-contracts";
import { fieldValue, newTextField, parseProductBarcode, PRODUCT_BARCODE_FIELD } from "./product-barcode";
import { applyDiff, diffProduct, mergeBlankOnly, type ImportForm } from "./product-merge";

const product = (name: string, extra: Partial<BarcodeProduct> = {}) =>
  ({
    item: { name, description: "From a database" },
    manufacturer: "Maker",
    modelNumber: "M-1",
    fields: [newTextField("Format", "Vinyl"), newTextField(PRODUCT_BARCODE_FIELD, "999")],
    ...extra,
  }) as BarcodeProduct;

const empty: ImportForm = {
  name: "",
  description: "",
  manufacturer: "",
  modelNumber: "",
  fields: [],
};
const barcode = parseProductBarcode("036000291452")!;

describe("mergeBlankOnly", () => {
  it("never overwrites what the user typed", () => {
    const { form } = mergeBlankOnly(
      { ...empty, name: "Mine", fields: [newTextField("Format", "Tape")] },
      product("Theirs")
    );
    expect(form.name).toBe("Mine");
    expect(form.description).toBe("From a database");
    expect(form.fields.map(f => f.textValue)).toEqual(["Tape"]);
  });

  it("replaces template defaults and unchanged earlier imports", () => {
    const first = mergeBlankOnly({ ...empty, name: "Template name" }, product("First"), { name: "Template name" });
    expect(first.form.name).toBe("First");
    const edited = { ...first.form, description: "My notes" };
    const second = mergeBlankOnly(edited, product("Second", { fields: [] }), first.auto);
    expect(second.form.name).toBe("Second");
    expect(second.form.description).toBe("My notes");
    expect(second.form.fields).toEqual([]);
  });

  it("drops an earlier product's values that the next one does not have", () => {
    const first = mergeBlankOnly(empty, product("First"));
    const second = mergeBlankOnly(first.form, product("Second", { modelNumber: "" }), first.auto);
    expect(second.form.modelNumber).toBe("");
  });

  it("keeps a template default through repeated imports that lack the value", () => {
    const bare = product("x", { item: { name: "", description: "" } as BarcodeProduct["item"] });
    const first = mergeBlankOnly({ ...empty, name: "Template name" }, bare, { name: "Template name" });
    expect(mergeBlankOnly(first.form, bare, first.auto).form.name).toBe("Template name");
  });

  it("does not take the managed barcode fields from a provider", () => {
    expect(mergeBlankOnly(empty, product("x")).form.fields.map(f => f.name)).toEqual(["Format"]);
  });
});

describe("diffProduct", () => {
  const current = {
    name: "Mine",
    description: "",
    manufacturer: "Maker",
    modelNumber: null,
    barcode: "0036000291452",
    fields: [],
  };

  it("lists only differing values and pre-ticks only blank ones", () => {
    const rows = diffProduct(current, product("Theirs"), barcode);
    expect(rows.map(r => [r.id, r.selected])).toEqual([
      ["name", false],
      ["description", true],
      ["modelNumber", true],
      ["field:Format", true],
    ]);
  });

  it("offers the barcode alone when there is no product", () => {
    expect(diffProduct({ ...current, barcode: "" }, null, barcode).map(r => r.id)).toEqual(["barcode"]);
  });

  it("never turns the user's numeric field into text", () => {
    const year = { ...newTextField("Format", ""), type: "number", numberValue: 1977 };
    const rows = diffProduct({ ...current, fields: [year] }, product("x"), barcode);
    expect(rows.map(r => r.id)).not.toContain("field:Format");
    expect(applyDiff({ ...empty, fields: [year] }, rows, barcode).fields[0]).toEqual(year);
  });

  it("updates the text field that was compared when a number shares its name", () => {
    const number = { ...newTextField("Format", ""), type: "number", numberValue: 7 };
    const text = newTextField("Format", "Tape");
    const rows = diffProduct({ ...current, fields: [number, text] }, product("x"), barcode).map(r => ({
      ...r,
      selected: r.id === "field:Format",
    }));
    const next = applyDiff({ ...empty, fields: [number, text] }, rows, barcode);
    expect(next.fields).toEqual([number, { ...text, textValue: "Vinyl" }]);
  });

  it("keeps every value of a repeated identifier", () => {
    const fields = [newTextField("Matrix / Runout", "Side A"), newTextField("Matrix / Runout", "Side B")];
    const found = product("x", { fields });
    const old = { ...newTextField("Matrix / Runout", "old"), id: "kept" };
    const rows = diffProduct({ ...current, fields: [old] }, found, barcode).filter(r => r.kind === "field");
    expect(rows).toHaveLength(1);
    const next = applyDiff({ ...empty, fields: [old] }, [{ ...rows[0]!, selected: true }], barcode);
    expect(next.fields.map(f => [f.id, f.textValue])).toEqual([
      ["kept", "Side A"],
      [null, "Side B"],
    ]);
    expect(diffProduct({ ...current, fields: next.fields }, found, barcode).filter(r => r.kind === "field")).toEqual(
      []
    );
  });

  it("cuts long text to the server's byte limits without splitting a character", () => {
    const long = "あ".repeat(400);
    const found = product(long, { fields: [newTextField("Note", long)] });
    const { form } = mergeBlankOnly(empty, found);
    const bytes = (v: string) => new TextEncoder().encode(v).length;
    expect(form.name).toBe("あ".repeat(85));
    expect(bytes(form.fields[0]!.textValue)).toBe(498);
  });

  it("applies only the ticked rows", () => {
    const item = { ...empty, name: "Mine" };
    const rows = diffProduct({ ...current, barcode: "" }, product("Theirs"), barcode);
    const next = applyDiff(item, rows, barcode);
    expect(next.name).toBe("Mine");
    expect(next.modelNumber).toBe("M-1");
    expect(fieldValue(next.fields, PRODUCT_BARCODE_FIELD)).toBe("036000291452");
    expect(fieldValue(next.fields, "Format")).toBe("Vinyl");
  });
});
