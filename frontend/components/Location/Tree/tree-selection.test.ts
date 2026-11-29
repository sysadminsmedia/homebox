import { describe, expect, test, vi } from "vitest";
import { nextTick, ref } from "vue";
import { createTreeSelection } from "./tree-selection";
import type { TreeItem } from "~~/lib/api/types/data-contracts";

const node = (id: string, type: "location" | "item", children: TreeItem[] = []): TreeItem => ({
  id,
  name: id,
  type,
  children,
});

// house
// ├── kitchen
// │   ├── drawer (item)
// │   │   └── fork (item)
// │   └── pan (item)
// └── garage
//     └── drill (item)
// office
function makeTree(): TreeItem[] {
  return [
    node("house", "location", [
      node("kitchen", "location", [node("drawer", "item", [node("fork", "item")]), node("pan", "item")]),
      node("garage", "location", [node("drill", "item")]),
    ]),
    node("office", "location"),
  ];
}

function setup(showItems = true) {
  const tree = ref<TreeItem[]>(makeTree());
  const onMove = vi.fn(async () => {});
  const sel = createTreeSelection(tree, ref(showItems), onMove);
  return { tree, sel, onMove };
}

describe("tree selection", () => {
  test("toggle and disable", () => {
    const { sel } = setup();
    sel.enable();
    sel.toggle("pan");
    expect(sel.isSelected("pan")).toBe(true);
    sel.toggle("pan");
    expect(sel.isSelected("pan")).toBe(false);
    sel.toggle("pan");
    sel.disable();
    expect(sel.active.value).toBe(false);
    expect(sel.selected.value.size).toBe(0);
  });

  test("toggleChildren selects all descendants but not the node itself", () => {
    const { sel } = setup();
    sel.toggleChildren("kitchen");
    expect([...sel.selected.value].sort()).toEqual(["drawer", "fork", "pan"]);
    expect(sel.isSelected("kitchen")).toBe(false);
    expect(sel.childrenState("kitchen")).toBe(true);

    sel.toggle("pan");
    expect(sel.childrenState("kitchen")).toBe("indeterminate");

    // partially selected -> selects all
    sel.toggleChildren("kitchen");
    expect(sel.childrenState("kitchen")).toBe(true);

    // fully selected -> deselects all
    sel.toggleChildren("kitchen");
    expect(sel.childrenState("kitchen")).toBe(false);
    expect(sel.selected.value.size).toBe(0);
  });

  test("toggleChildren skips items when items are hidden", () => {
    const { sel } = setup(false);
    sel.toggleChildren("house");
    expect([...sel.selected.value].sort()).toEqual(["garage", "kitchen"]);
  });

  test("topMost drops entries whose ancestor is selected", () => {
    const { sel } = setup();
    expect(sel.topMost(["kitchen", "drawer", "fork", "drill"]).sort()).toEqual(["drill", "kitchen"]);
  });

  test("canDrop rejects self, descendants and no-op moves", () => {
    const { sel } = setup();
    expect(sel.canDrop(["kitchen"], "kitchen")).toBe(false);
    expect(sel.canDrop(["kitchen"], "drawer")).toBe(false);
    expect(sel.canDrop(["house"], "fork")).toBe(false);
    expect(sel.canDrop(["pan"], "kitchen")).toBe(false); // already there
    expect(sel.canDrop(["pan"], "garage")).toBe(true);
    expect(sel.canDrop(["pan"], "drawer")).toBe(true); // items can contain items
    expect(sel.canDrop(["kitchen"], "office")).toBe(true);
    expect(sel.canDrop(["pan", "drill"], "kitchen")).toBe(true); // drill moves
    expect(sel.canDrop([], "office")).toBe(false);
    expect(sel.canDrop(["pan"], "unknown")).toBe(false);
  });

  test("move sends only top-most entries not already in the target", async () => {
    const { sel, onMove } = setup();
    await sel.move(["kitchen", "drawer", "fork", "drill", "office"], "garage");
    // kitchen and office move; drill already lives in garage, drawer/fork follow kitchen
    expect(onMove).toHaveBeenCalledWith(["kitchen", "office"], "garage");
  });

  test("move does nothing for invalid targets", async () => {
    const { sel, onMove } = setup();
    await sel.move(["house"], "pan");
    await sel.move(["pan"], "kitchen");
    expect(onMove).not.toHaveBeenCalled();
  });

  test("selection is pruned when entities disappear after refresh", async () => {
    const { tree, sel } = setup();
    sel.toggle("pan");
    sel.toggle("office");
    tree.value = tree.value.filter(n => n.id !== "office");
    await nextTick();
    expect([...sel.selected.value]).toEqual(["pan"]);
  });
});
