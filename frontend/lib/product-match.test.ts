import { describe, expect, it } from "vitest";

import type { BarcodeProduct, EntitySummary } from "./api/types/data-contracts";
import { rankInventory, scoreProduct } from "./product-match";

const product = (name: string, manufacturer = "", modelNumber = "") =>
  ({
    item: { name, description: "" },
    manufacturer,
    modelNumber,
  }) as BarcodeProduct;

const item = (name: string, manufacturer = "", modelNumber = "", description = "") =>
  ({ id: name, name, manufacturer, modelNumber, description }) as EntitySummary;

const drill = product("DeWalt 20V MAX Cordless Drill Driver Kit", "DeWalt", "DCD771C2");

describe("scoreProduct", () => {
  it("ranks an equal model number as likely", () => {
    expect(scoreProduct(drill, item("Garage drill", "DeWalt", "dcd-771c2"))).toBe("likely");
  });

  it("only calls an equal model from another maker possible", () => {
    expect(scoreProduct(drill, item("Widget", "Acme", "DCD771C2"))).toBe("possible");
  });

  it("finds a model number written in the name", () => {
    expect(scoreProduct(drill, item("DeWalt DCD771C2"))).toBe("likely");
    expect(scoreProduct(product("Sony WH-1000XM4 Headphones"), item("Headphones", "", "WH1000XM4"))).toBe("likely");
  });

  it("ranks a closely matching name", () => {
    expect(scoreProduct(drill, item("Cordless drill driver", "DeWalt"))).toBe("likely");
    expect(scoreProduct(drill, item("DeWalt drill"))).toBe("possible");
  });

  it("does not match on the brand alone or on unrelated names", () => {
    expect(scoreProduct(drill, item("DeWalt tape measure", "DeWalt"))).toBeNull();
    expect(scoreProduct(drill, item("Kitchen mixer"))).toBeNull();
  });
});

describe("rankInventory", () => {
  it("returns every match, likely first, each at its best confidence", () => {
    const ranked = rankInventory(
      [product("Unrelated thing"), drill],
      [item("A DeWalt drill"), item("Kitchen mixer"), item("Z drill", "DeWalt", "DCD771C2")]
    );
    expect(ranked.map(m => [m.item.name, m.confidence])).toEqual([
      ["Z drill", "likely"],
      ["A DeWalt drill", "possible"],
    ]);
  });
});
