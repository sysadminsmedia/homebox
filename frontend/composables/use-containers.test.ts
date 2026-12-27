import { describe, expect, it } from "vitest";
import { filterContainers, flattenTree } from "./use-containers";
import type { TreeItem } from "~~/lib/api/types/data-contracts";

const node = (id: string, name: string, assetId: string, children: TreeItem[] = []) =>
  ({ id, name, assetId, typeId: "type", type: "item", children }) as TreeItem;

const tree = [
  node("bedroom", "Bedroom", "000-001", [
    node("winter", "Winter clothes", "000-078"),
    node("summer", "Summer clothes", "000-079", [node("box", "Box", "000-002")]),
  ]),
  node("garage", "Garage", "000-003", [node("sid-in-name", "Shelf 000-078", "000-080")]),
];
const ids = (search: string) => filterContainers(search, flattenTree(tree)).map(item => item.id);

describe("filterContainers", () => {
  it("filters by asset ID when the query starts with a hash", () => {
    expect(ids("#000-078")).toEqual(["winter"]);
  });

  it("keeps name and path search when the query has no hash", () => {
    expect(ids("winter")).toEqual(["winter"]);
    expect(ids("Garage")).toEqual(["garage", "sid-in-name"]);
  });
});

describe("flattenTree", () => {
  it("gives each entity its path", () => {
    expect(flattenTree(tree).find(item => item.id === "box")!.treeString).toBe("Bedroom > Summer clothes > Box");
  });

  it("leaves out an entity with everything in it", () => {
    expect(flattenTree(tree, "summer").map(item => item.id)).toEqual(["bedroom", "winter", "garage", "sid-in-name"]);
  });
});
