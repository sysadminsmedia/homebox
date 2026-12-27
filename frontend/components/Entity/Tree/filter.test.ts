import { describe, expect, test } from "vitest";
import { filterTree, type TreeNode } from "./filter";
import type { TreeItem } from "~~/lib/api/types/data-contracts";

const node = (name: string, typeId: string, children: TreeItem[] = []) =>
  ({ id: name, name, typeId, children }) as TreeItem;

// Muted nodes are in brackets
const draw = (nodes: TreeNode[]): string =>
  nodes.map(n => (n.muted ? `[${n.name}]` : n.name) + (n.children.length > 0 ? `(${draw(n.children)})` : "")).join(" ");

const tree = [
  node("Attic", "location", [
    node("Cabinet", "item", [node("Drawer", "location"), node("Lamp", "item")]),
    node("Rug", "item"),
  ]),
  node("Loose", "item"),
];

describe("filterTree", () => {
  test("nothing hidden shows everything", () => {
    expect(draw(filterTree(tree, new Set()))).toBe("Attic(Cabinet(Drawer Lamp) Rug) Loose");
  });

  test("a hidden entity stays, muted, on the way to one that is shown", () => {
    expect(draw(filterTree(tree, new Set(["item"])))).toBe("Attic([Cabinet](Drawer))");
    expect(draw(filterTree(tree, new Set(["location"])))).toBe("[Attic](Cabinet(Lamp) Rug) Loose");
  });

  test("hiding every type leaves nothing", () => {
    expect(filterTree(tree, new Set(["item", "location"]))).toEqual([]);
  });

  test("types that no longer exist don't matter", () => {
    expect(draw(filterTree(tree, new Set(["deleted"])))).toBe(draw(tree));
  });
});
