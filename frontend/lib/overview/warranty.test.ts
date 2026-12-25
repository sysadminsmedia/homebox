import { describe, expect, test } from "vitest";
import type { CoverageItem } from "../api/types/data-contracts";
import { daysBetween } from "./dates";
import { groupWarranties, warrantyStatus } from "./warranty";

const item = (name: string, more: Partial<CoverageItem> = {}): CoverageItem => ({
  id: name,
  name,
  quantity: 1,
  value: 0,
  insured: false,
  lifetimeWarranty: false,
  warrantyExpires: "",
  ...more,
});

const today = "2026-12-24";
const expiring = (date: string, window = 90) => warrantyStatus(item("x", { warrantyExpires: date }), today, window);

describe("daysBetween", () => {
  test("counts calendar days, also across a DST change", () => {
    expect(daysBetween("2027-03-13", "2027-03-15")).toBe(2);
    expect(daysBetween("2026-12-24", "2026-12-23")).toBe(-1);
    expect(daysBetween("2026-12-24", "")).toBeNull();
  });
});

describe("warrantyStatus", () => {
  test("boundaries of the window", () => {
    expect(expiring("2026-12-23")).toEqual({ kind: "expired", days: -1 });
    expect(expiring("2026-12-24")).toEqual({ kind: "expiring", days: 0 });
    expect(expiring("2027-03-24")).toEqual({ kind: "expiring", days: 90 });
    expect(expiring("2027-03-25")).toEqual({ kind: "active", days: 91 });
    expect(expiring("2027-01-23", 30)).toEqual({ kind: "expiring", days: 30 });
    expect(expiring("2027-01-24", 30)).toEqual({ kind: "active", days: 31 });
  });

  test("lifetime wins over a past date", () => {
    const status = warrantyStatus(item("x", { lifetimeWarranty: true, warrantyExpires: "2000-01-01" }), today, 90);
    expect(status).toEqual({ kind: "lifetime", days: null });
  });

  test("no date, or the old year-1 way of writing none, is no warranty", () => {
    expect(expiring("")).toBeNull();
    expect(expiring("0001-01-01")).toBeNull();
  });
});

test("groupWarranties sorts each group", () => {
  const dated = (name: string, date: string) => item(name, { warrantyExpires: date });
  const groups = groupWarranties(
    [
      dated("old", "2020-01-01"),
      dated("recent", "2026-12-01"),
      dated("later", "2027-02-01"),
      dated("soon", "2026-12-30"),
      dated("far", "2029-01-01"),
      dated("near", "2028-01-01"),
      item("b", { lifetimeWarranty: true }),
      item("a", { lifetimeWarranty: true }),
      item("none"),
    ],
    today,
    90
  );
  const names = (kind: keyof typeof groups) => groups[kind].map(row => row.item.name);
  expect(names("expiring")).toEqual(["soon", "later"]);
  expect(names("active")).toEqual(["near", "far"]);
  expect(names("lifetime")).toEqual(["a", "b"]);
  expect(names("expired")).toEqual(["recent", "old"]);
});
