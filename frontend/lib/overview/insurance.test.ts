import { describe, expect, test } from "vitest";
import type { CoverageItem } from "../api/types/data-contracts";
import { filterInsurance, insuranceSummary } from "./insurance";

const item = (name: string, value: number, insured: boolean): CoverageItem => ({
  id: name,
  name,
  quantity: 1,
  value,
  insured,
  lifetimeWarranty: false,
  warrantyExpires: "",
});

const items = [item("Camera", 500, true), item("Sofa", 800, false), item("Mug", 0, false)];

describe("insuranceSummary", () => {
  test("counts and totals each side; unpriced items count and add nothing", () => {
    expect(insuranceSummary(items)).toEqual({
      insuredCount: 1,
      insuredValue: 500,
      uninsuredCount: 2,
      uninsuredValue: 800,
      percentInsured: 33,
    });
  });

  test("never rounds up to 100%", () => {
    const many = Array.from({ length: 200 }, (_, i) => item(String(i), 1, i > 0));
    expect(insuranceSummary(many).percentInsured).toBe(99);
  });

  test("is all zero with no items", () => {
    expect(insuranceSummary([]).percentInsured).toBe(0);
  });
});

test("filterInsurance filters by tab and name, then sorts", () => {
  const names = (tab: "all" | "insured" | "uninsured", q: string, sort: "desc" | "asc" | "name") =>
    filterInsurance(items, { tab, q, sort }).map(i => i.name);
  expect(names("all", "", "desc")).toEqual(["Sofa", "Camera", "Mug"]);
  expect(names("uninsured", "", "asc")).toEqual(["Mug", "Sofa"]);
  expect(names("insured", "", "name")).toEqual(["Camera"]);
  expect(names("all", " SOF ", "name")).toEqual(["Sofa"]);
  expect(items.map(i => i.name)).toEqual(["Camera", "Sofa", "Mug"]);
});
