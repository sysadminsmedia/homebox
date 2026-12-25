import { describe, expect, it, vi } from "vitest";

import type { BarcodeProduct, EntitySummary } from "./api/types/data-contracts";
import { parseProductBarcode } from "./product-barcode";
import { findInventoryMatches, type InventoryDeps } from "./product-inventory";

const barcode = parseProductBarcode("036000291452")!;
const item = (name: string) => ({
  id: name,
  name,
  manufacturer: "",
  modelNumber: "",
  description: "",
});
const found = {
  item: { name: "Cordless drill driver", description: "" },
  manufacturer: "",
} as BarcodeProduct;
const on = { external: true, providers: 1 };

function deps(over: Partial<InventoryDeps> = {}): InventoryDeps {
  return {
    barcodeValues: vi.fn(async () => [] as string[]),
    itemsByBarcode: vi.fn(async () => [] as EntitySummary[]),
    allItems: vi.fn(async () => [item("Cordless drill driver") as EntitySummary]),
    lookup: vi.fn(async () => ({ products: [found], problems: [] })),
    ...over,
  };
}

describe("findInventoryMatches", () => {
  it("queries every equivalent and hand-typed spelling, and returns all exact matches", async () => {
    const d = deps({
      barcodeValues: vi.fn(async () => ["0 36000 29145 2", "4006381333931"]),
      itemsByBarcode: vi.fn(async () => [item("b") as EntitySummary, item("a") as EntitySummary]),
    });
    const result = await findInventoryMatches(barcode, d, on);
    expect(d.itemsByBarcode).toHaveBeenCalledWith(["036000291452", "0036000291452", "0 36000 29145 2"]);
    expect(result).toMatchObject({ status: "done", external: "not-needed" });
    expect(result.status === "done" && result.matches.map(m => [m.item.name, m.confidence])).toEqual([
      ["a", "exact"],
      ["b", "exact"],
    ]);
    expect(d.lookup).not.toHaveBeenCalled();
  });

  it("asks no provider when the local search fails", async () => {
    for (const failing of ["barcodeValues", "itemsByBarcode"] as const) {
      const d = deps({
        [failing]: vi.fn(async () => Promise.reject(new Error("offline"))),
      });
      expect(await findInventoryMatches(barcode, d, on)).toEqual({
        status: "local-error",
      });
      expect(d.lookup).not.toHaveBeenCalled();
    }
  });

  it("asks no provider without opting in or with none enabled", async () => {
    const d = deps();
    expect(await findInventoryMatches(barcode, d, { external: false, providers: 6 })).toMatchObject({
      external: "disabled",
    });
    expect(await findInventoryMatches(barcode, d, { external: true, providers: 0 })).toMatchObject({
      external: "no-providers",
    });
    expect(d.lookup).not.toHaveBeenCalled();
  });

  it("asks no provider once consent is withdrawn during the local search", async () => {
    let external = true;
    const d = deps({
      itemsByBarcode: vi.fn(async () => {
        external = false;
        return [] as EntitySummary[];
      }),
    });
    const options = {
      get external() {
        return external;
      },
      providers: 1,
    };
    expect(await findInventoryMatches(barcode, d, options)).toMatchObject({ external: "disabled" });
    expect(d.lookup).not.toHaveBeenCalled();
  });

  it("fuzzy matches the inventory against what the providers returned", async () => {
    const result = await findInventoryMatches(barcode, deps(), on);
    expect(result).toMatchObject({
      external: "searched",
      matches: [{ confidence: "likely" }],
    });
  });

  it("passes lookup problems on", async () => {
    const d = deps({
      lookup: vi.fn(async () => ({
        products: [],
        problems: ["rate-limited" as const],
      })),
    });
    expect(await findInventoryMatches(barcode, d, on)).toMatchObject({
      problems: ["rate-limited"],
      matches: [],
    });
  });

  it("concludes nothing when the full item list cannot be read", async () => {
    const d = deps({
      allItems: vi.fn(async () => Promise.reject(new Error("offline"))),
    });
    expect(await findInventoryMatches(barcode, d, on)).toEqual({
      status: "local-error",
    });
  });
});
