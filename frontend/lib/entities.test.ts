import { describe, expect, test } from "vitest";
import {
  defaultCapabilities,
  defaultType,
  fitsFieldKind,
  invalidFields,
  legacyEntityRoute,
  menuFirst,
  splitFields,
} from "./entities";
import type { EntityFieldData, EntityTypeFieldData, EntityTypeSummary } from "~~/lib/api/types/data-contracts";

const value = (name: string, textValue: string, type = "text") =>
  ({ id: name, name, type, textValue, numberValue: 0, booleanValue: false }) as EntityFieldData;
const definition = (name: string, type: string, required = false, defaultValue = "") =>
  ({ id: name, name, type, required, defaultValue }) as EntityTypeFieldData;

describe("entities", () => {
  test("old routes keep their tab, query and hash", () => {
    const to = { query: { a: "1" }, hash: "#x" };
    expect(legacyEntityRoute({ path: "/item/123/edit", ...to })).toEqual({ path: "/entity/123/edit", ...to });
    expect(legacyEntityRoute({ path: "/LOCATION/ABC/", ...to })).toEqual({ path: "/entity/ABC", ...to });
  });

  test("only plain values fit a kind", () => {
    expect(fitsFieldKind("number", "-1.50")).toBe(true);
    expect(fitsFieldKind("number", "007")).toBe(false);
    expect(fitsFieldKind("time", "2026-02-28")).toBe(true);
    expect(fitsFieldKind("time", "2026-02-30")).toBe(false);
    expect(fitsFieldKind("time", "2026-13-01")).toBe(false);
    expect(fitsFieldKind("boolean", "yes")).toBe(false);
  });

  test("values that match a definition are split from free-form ones", () => {
    const definitions = [definition("Voltage", "number", true), definition("Code", "number", false, "5")];
    const fields = [value("Code", "007"), value("Colour", "Blue"), value("Voltage", "18")];

    const { defined, freeForm } = splitFields(fields, definitions);
    expect(defined.map(f => f.textValue)).toEqual(["18", ""]);
    expect(freeForm.map(f => f.name)).toEqual(["Code", "Colour"]);
    expect(splitFields(fields, definitions, true).defined[1]!.textValue).toBe("5");
  });

  test("required and malformed values are reported", () => {
    const definitions = [definition("A", "number", true), definition("B", "number"), definition("C", "boolean", true)];
    expect(invalidFields([value("A", ""), value("B", "1e5"), value("C", "")], definitions)).toEqual(["A", "B"]);
  });

  test("the Create menu decides which type comes first", () => {
    const type = (name: string, isLocation: boolean, menuPosition: number | null = null) =>
      ({ id: name, name, menuPosition, capabilities: defaultCapabilities(isLocation) }) as EntityTypeSummary;
    const types = [type("Book", false), type("Item", false, 1), type("Room", true, 0), type("Shelf", true)];

    expect(menuFirst(types).map(t => t.name)).toEqual(["Room", "Item", "Book", "Shelf"]);
    expect(defaultType(types)?.name).toBe("Room");
    expect(defaultType(types, "inside")?.name).toBe("Item");
    expect(defaultType(types, "product")?.name).toBe("Item");
    expect(defaultType(types, "standalone")?.name).toBe("Room");
    // Falls back to whatever there is
    expect(defaultType([types[3]!], "product")?.name).toBe("Shelf");
    expect(defaultType([])).toBeNull();
  });
});
