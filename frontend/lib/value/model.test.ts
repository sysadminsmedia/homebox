import { describe, expect, test } from "vitest";
import type { ValueItem, ValueReport } from "../api/types/data-contracts";
import {
  type Filters,
  barWidth,
  buildIndex,
  filterItems,
  groupByLocation,
  groupByTag,
  summarize,
  toCsv,
  treeOptions,
} from "./model";

const tag = (id: string, name: string, parentId?: string, isVehicle = false) => ({
  id,
  name,
  parentId,
  isVehicle,
  color: "",
  icon: "",
});

const item = (id: string, value: number | undefined, more: Partial<ValueItem> = {}): ValueItem => ({
  id,
  name: id,
  quantity: 1,
  value,
  asOf: "",
  tagIds: [],
  ...more,
});

const report: ValueReport = {
  history: [],
  locations: [
    { id: "home", name: "Home" },
    { id: "garage", name: "Garage", parentId: "home" },
    { id: "shelf", name: "Shelf", parentId: "garage" },
    { id: "office", name: "Office", parentId: "home" },
  ],
  tags: [
    tag("auto", "Automotive"),
    tag("cars", "Vehicles", "auto", true),
    tag("parts", "Spares", "cars"),
    tag("tools", "Tools"),
  ],
  items: [
    item("Truck", 100, {
      locationId: "home",
      tagIds: ["parts"],
      asOf: "2026-01-02",
    }),
    item("Drill", 10, {
      quantity: 3,
      locationId: "shelf",
      tagIds: ["tools", "auto"],
      asOf: "2026-03-01",
    }),
    item("Jack", 5, { locationId: "garage", tagIds: ["auto", "cars"] }),
    item("Gift", 0, { locationId: "office" }),
    item("Box", undefined),
  ],
};
const index = buildIndex(report);
const all: Filters = {
  q: "",
  scope: "all",
  locationId: "",
  tagId: "",
  sort: "desc",
};
const names = (f: Partial<Filters>) => filterItems(index, { ...all, ...f }).map(i => i.name);
const brief = (groups: ReturnType<typeof groupByTag>) => groups.map(g => [g.id, g.value, g.count, g.direct] as const);

describe("filterItems", () => {
  test("a location or tag filter includes descendants", () => {
    expect(names({ locationId: "garage" })).toEqual(["Drill", "Jack"]);
    expect(names({ tagId: "cars" })).toEqual(["Truck", "Jack"]);
  });

  test("scope splits vehicles from household", () => {
    expect(names({ scope: "vehicles" })).toEqual(["Truck", "Jack"]);
    expect(names({ scope: "household" })).toEqual(["Drill", "Gift", "Box"]);
  });

  test("search covers name, location path, tags and ancestor tags", () => {
    expect(names({ q: "drIll" })).toEqual(["Drill"]);
    expect(names({ q: "home / office" })).toEqual(["Gift"]);
    expect(names({ q: "spares" })).toEqual(["Truck"]);
    expect(names({ q: "automotive" })).toEqual(["Truck", "Drill", "Jack"]);
  });

  test("sorts, with unvalued and undated items last", () => {
    expect(names({ sort: "desc" })).toEqual(["Truck", "Drill", "Jack", "Gift", "Box"]);
    expect(names({ sort: "asc" })).toEqual(["Gift", "Jack", "Drill", "Truck", "Box"]);
    expect(names({ sort: "name" })).toEqual(["Box", "Drill", "Gift", "Jack", "Truck"]);
    expect(names({ sort: "date" }).slice(0, 2)).toEqual(["Drill", "Truck"]);
  });
});

describe("summarize", () => {
  test("totals whole records and splits vehicles", () => {
    expect(summarize(index, report.items)).toEqual({
      total: 115,
      household: 10,
      vehicles: 105,
      count: 5,
      valued: 4,
    });
  });
});

describe("groupByLocation", () => {
  test("unfiltered groups are at depth two", () => {
    const groups = groupByLocation(index, report.items, "");
    expect(brief(groups)).toEqual([
      ["home", 100, 1, false],
      ["garage", 15, 2, false],
      ["", 0, 1, false],
      ["office", 0, 1, false],
    ]);
    expect(groups[1]!.label).toBe("Home / Garage");
  });

  test("a selected location shows children and its own items", () => {
    const groups = groupByLocation(index, filterItems(index, { ...all, locationId: "garage" }), "garage");
    expect(brief(groups)).toEqual([
      ["shelf", 10, 1, false],
      ["garage", 5, 1, true],
    ]);
    expect(groups[0]!.label).toBe("Shelf");
  });
});

describe("groupByTag", () => {
  test("unfiltered groups are root tags, each item once per root", () => {
    expect(brief(groupByTag(index, report.items, ""))).toEqual([
      ["auto", 115, 3, false],
      ["tools", 10, 1, false],
      ["", 0, 2, false],
    ]);
  });

  test("a selected tag counts an item under its child, not also directly", () => {
    const items = filterItems(index, { ...all, tagId: "auto" });
    expect(brief(groupByTag(index, items, "auto"))).toEqual([
      ["cars", 105, 2, false],
      ["auto", 10, 1, true],
    ]);
  });
});

test("a missing parent is a root and a cycle terminates", () => {
  const broken = buildIndex({
    history: [],
    locations: [{ id: "a", name: "A", parentId: "gone" }],
    tags: [tag("x", "X", "y"), tag("y", "Y", "x")],
    items: [item("i", 1, { locationId: "a", tagIds: ["x"] })],
  });
  expect(groupByLocation(broken, [item("i", 1, { locationId: "a" })], "")[0]!.label).toBe("A");
  expect(filterItems(broken, { ...all, tagId: "y" })).toHaveLength(1);
});

test("toCsv quotes, neutralizes formulas in text and links under a sub-path", () => {
  const csv = toCsv(
    index,
    [
      item("id1", -2, {
        name: '=SUM("A1")',
        locationId: "shelf",
        tagIds: ["tools"],
        asOf: "2026-03-01",
      }),
      item("id2", undefined, { name: "@x" }),
    ],
    "https://host/homebox/"
  );
  expect(csv.split("\r\n")).toEqual([
    '"Name","Location","Tags","Quantity","Est. value","As of","Homebox link"',
    `"'=SUM(""A1"")","Home / Garage / Shelf","Tools","1","-2","2026-03-01","https://host/homebox/item/id1"`,
    `"'@x","","","1","","","https://host/homebox/item/id2"`,
  ]);
});

test("treeOptions lists each node under its parent, by name", () => {
  expect(treeOptions(index.locations)).toEqual([
    { id: "home", name: "Home", depth: 0 },
    { id: "garage", name: "Garage", depth: 1 },
    { id: "shelf", name: "Shelf", depth: 2 },
    { id: "office", name: "Office", depth: 1 },
  ]);
  const cycle = new Map([
    ["x", { id: "x", name: "X", parentId: "y" }],
    ["y", { id: "y", name: "Y", parentId: "x" }],
  ]);
  expect(treeOptions(cycle)).toHaveLength(2);
});

test.each(["=", "+", "-", "@", " =", "\n+", "\t-", "\r\n@", "\t", "\r"])(
  "toCsv neutralizes %j in item, location and tag names",
  start => {
    const name = `${start}1`;
    const nasty = buildIndex({
      history: [],
      locations: [{ id: "l", name }],
      tags: [tag("t", name)],
      items: [item("i", 1, { name, locationId: "l", tagIds: ["t"] })],
    });
    const csv = toCsv(nasty, nasty.items, "https://host");
    expect(csv.split(`"'${name}"`)).toHaveLength(4);
  }
);

test("barWidth is a share of the largest group, never negative", () => {
  expect(barWidth(5, 10)).toBe("50%");
  expect(barWidth(-5, 10)).toBe("0%");
});
