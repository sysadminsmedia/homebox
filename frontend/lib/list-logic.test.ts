import { describe, expect, it, vi } from "vitest";

import { alphaKey, availableLetters, jumpIndex, pagePosition, serverJumpOffset } from "./alphabet";
import { cardSubtitle } from "./card-subtitle";
import { countNodes, countTreeItems, entriesByName, treeStateKey, onlyLocations, prepareTree } from "./list-controls";
import { showAlphabetRail } from "./list-settings";
import { filterChips, insuredParam, parseFieldParams, type SearchFilterState } from "./search-filters";

describe("alphabet", () => {
  it("files names by their first letter, ignoring case and accents", () => {
    expect(alphaKey(" éclair")).toBe("E");
    expect(alphaKey("10mm socket")).toBe("#");
    expect(alphaKey("Ящик")).toBe("#");
    expect([...availableLetters(["apple", "Avocado", "7up"])]).toEqual(["A", "#"]);
  });

  it("jumps to the letter, the next one, or the end", () => {
    const names = ["7up", "apple", "Cherry", "date", "Ящик"];
    expect(jumpIndex(names, "#")).toBe(0);
    expect(jumpIndex(names, "C")).toBe(2);
    expect(jumpIndex(names, "B")).toBe(2);
    expect(jumpIndex(names, "Z")).toBe(4);
    expect(jumpIndex([], "A")).toBe(-1);
    expect(jumpIndex([], "#")).toBe(-1);
    expect(jumpIndex(["apple", "banana"], "#")).toBe(0);
  });

  // 2 digit names, 3 a, 4 b, 1 z
  const ascending = ["1", "2", "a", "a", "a", "b", "b", "b", "b", "z"];
  const countBefore = async (value: string) => ascending.filter(n => n < value).length;

  it("finds a letter's offset in an ascending server list", async () => {
    expect(await serverJumpOffset("#", "asc", 10, countBefore)).toBe(0);
    expect(await serverJumpOffset("A", "asc", 10, countBefore)).toBe(2);
    expect(await serverJumpOffset("B", "asc", 10, countBefore)).toBe(5);
    expect(await serverJumpOffset("C", "asc", 10, countBefore)).toBe(9);
  });

  it("finds a letter's offset in a descending server list", async () => {
    // z b b b b a a a 2 1
    expect(await serverJumpOffset("B", "desc", 10, countBefore)).toBe(1);
    expect(await serverJumpOffset("A", "desc", 10, countBefore)).toBe(5);
    expect(await serverJumpOffset("#", "desc", 10, countBefore)).toBe(8);
  });

  it("starts a descending Z jump at the top without asking the server", async () => {
    const count = vi.fn(countBefore);
    expect(await serverJumpOffset("Z", "desc", 10, count)).toBe(0);
    expect(count).not.toHaveBeenCalled();
  });

  it("never pages past the end", async () => {
    expect(await serverJumpOffset("Z", "asc", 4, async () => 4)).toBe(3);
    expect(pagePosition(3, 2)).toEqual({ page: 2, index: 1 });
  });
});

describe("rail threshold", () => {
  it("appears from the threshold on, unless turned off", () => {
    expect(showAlphabetRail(24, 25)).toBe(false);
    expect(showAlphabetRail(25, 25)).toBe(true);
    expect(showAlphabetRail(500, 0)).toBe(false);
    expect(showAlphabetRail(25, "junk")).toBe(true);
  });
});

type Node = { id: string; name: string; type: string; children: Node[] };
const node = (name: string, type = "location", children: Node[] = []): Node => ({ id: name, name, type, children });

describe("location and tag lists", () => {
  const tree = [
    node("Shed", "location", [node("Shelf 10"), node("Shelf 2", "location", [node("Saw", "item")])]),
    node("Attic"),
    node("Garage", "location", [node("Hammer", "item"), node("Nails", "item")]),
  ];
  const counts = countTreeItems(tree);
  const options = {
    query: "",
    sort: "name" as const,
    hideEmpty: false,
    count: (n: Node) => counts.get(n.id) ?? 0,
    isEntry: (n: Node) => n.type === "location",
  };
  const names = (list: Node[]): string[] => list.map(n => n.name);

  it("counts items through the subtree", () => {
    expect(counts.get("Shed")).toBe(1);
    expect(counts.get("Garage")).toBe(2);
    expect(counts.get("Attic")).toBe(0);
    expect(countNodes(tree)).toBe(8);
    expect(countNodes(onlyLocations(tree))).toBe(5);
  });

  it("sorts every level by name, numbers in order", () => {
    const result = prepareTree(tree, options);
    expect(names(result)).toEqual(["Attic", "Garage", "Shed"]);
    expect(names(result[2]!.children)).toEqual(["Shelf 2", "Shelf 10"]);
  });

  it("sorts by item count", () => {
    expect(names(prepareTree(tree, { ...options, sort: "count" }))).toEqual(["Garage", "Shed", "Attic"]);
  });

  it("hides empty locations but never items", () => {
    const result = prepareTree(tree, { ...options, hideEmpty: true });
    expect(names(result)).toEqual(["Garage", "Shed"]);
    expect(names(result[0]!.children)).toEqual(["Hammer", "Nails"]);
    expect(names(result[1]!.children)).toEqual(["Shelf 2"]);
  });

  it("searches, keeping and opening the way to a match", () => {
    const result = prepareTree(tree, { ...options, query: "saw" });
    expect(names(result)).toEqual(["Shed"]);
    expect(result[0]!.open).toBe(true);
    expect(result[0]!.children[0]!.open).toBe(true);
    expect(result[0]!.children[0]!.children[0]!.open).toBe(false);
  });

  it("keeps everything under a matching branch", () => {
    const result = prepareTree(tree, { ...options, query: "SHED" });
    expect(result[0]!.open).toBe(false);
    expect(names(result[0]!.children)).toEqual(["Shelf 2", "Shelf 10"]);
  });
});

const noFilters: SearchFilterState = {
  query: "",
  image: false,
  locations: [],
  tags: [],
  entityTypes: [],
  includeArchived: false,
  insured: "all",
  onlyWithPhoto: false,
  onlyWithoutPhoto: false,
  negateTags: false,
  matchAllTags: false,
  fields: [],
};

describe("filter chips", () => {
  it("is empty with nothing filtered", () => {
    expect(filterChips(noFilters)).toEqual([]);
  });

  it("lists one chip per active filter", () => {
    const chips = filterChips({
      ...noFilters,
      query: "drill",
      locations: [{ id: "1", name: "Shed" }],
      tags: [
        { id: "2", name: "Tools" },
        { id: "3", name: "Loaned" },
      ],
      entityTypes: [{ id: "4", name: "Item" }],
      includeArchived: true,
      insured: "no",
      matchAllTags: true,
      fields: [
        ["Color", "red"],
        ["Size", ""],
      ],
    });
    expect(chips.map(c => c.key)).toEqual([
      "query",
      "location:1",
      "tag:2",
      "tag:3",
      "entityType:4",
      "insured",
      "includeArchived",
      "matchAllTags",
      "field:0",
    ]);
  });

  it("shows the image instead of the text it overrides", () => {
    expect(filterChips({ ...noFilters, query: "drill", image: true }).map(c => c.key)).toEqual(["image"]);
  });

  it("maps the insured choice to the API parameter", () => {
    expect([insuredParam("all"), insuredParam("yes"), insuredParam("no")]).toEqual([undefined, true, false]);
  });

  it("reads one or many field parameters, keeping = in values", () => {
    expect(parseFieldParams("a=b=c")).toEqual([["a", "b=c"]]);
    expect(parseFieldParams(["a=1", "b=2"])).toEqual([
      ["a", "1"],
      ["b", "2"],
    ]);
    expect(parseFieldParams(undefined)).toEqual([]);
  });
});

describe("card subtitle", () => {
  const item = { assetId: "000-042", boxCode: "B7" };

  it("shows the chosen value", () => {
    expect(cardSubtitle(item, "none", false)).toBeNull();
    expect(cardSubtitle(item, "assetId", false)).toBe("000-042");
    expect(cardSubtitle(item, "boxCode", false)).toBe("B7");
  });

  it("holds or drops the row when blank", () => {
    for (const blank of [{ assetId: "", boxCode: "  " }, { assetId: "000-000" }]) {
      for (const mode of ["assetId", "boxCode"]) {
        expect(cardSubtitle(blank, mode, false)).toBe("—");
        expect(cardSubtitle(blank, mode, true)).toBeNull();
      }
    }
  });
});

describe("tree rail entries", () => {
  type Node = { id: string; name: string; children: Node[] };
  const node = (id: string, name: string, children: Node[] = []): Node => ({ id, name, children });

  it("files nested entries by name with the path that opens them", () => {
    const tree = [node("root", "Workshop", [node("b", "Banana"), node("z", "Zed")]), node("m", "Mango")];
    const entries = entriesByName(tree);

    expect(entries.map(e => e.name)).toEqual(["Banana", "Mango", "Workshop", "Zed"]);
    expect(entries[0]!.ancestors).toEqual(["root"]);
    expect(
      entries[
        jumpIndex(
          entries.map(e => e.name),
          "Z"
        )
      ]!.ancestors
    ).toEqual(["root"]);
    expect([...availableLetters(entries.map(e => e.name))]).toEqual(["B", "M", "W", "Z"]);
  });

  it("keys a node the way the tree remembers it", () => {
    expect(treeStateKey("1234-5678-9abc")).toBe("12345678");
  });
});
