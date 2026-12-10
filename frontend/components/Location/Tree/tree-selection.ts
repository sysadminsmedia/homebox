import type { InjectionKey, Ref } from "vue";
import { computed, ref, watch } from "vue";
import type { TreeItem } from "~~/lib/api/types/data-contracts";

export const TREE_DRAG_MIME = "application/x-homebox-tree-ids";

export type TreeIndexEntry = {
  item: TreeItem;
  parentId: string | null;
};

export type TreeSelection = {
  /** Checkboxes are visible */
  active: Ref<boolean>;
  selected: Ref<Set<string>>;
  /** IDs currently being dragged (top-most only) */
  dragging: Ref<string[]>;
  /** Row currently hovered as a drop target */
  dropTarget: Ref<string | null>;
  moving: Ref<boolean>;
  index: Ref<Map<string, TreeIndexEntry>>;
  /** When false, items are hidden in the tree and "select children" only affects locations */
  showItems: Ref<boolean>;

  enable: () => void;
  disable: () => void;
  isSelected: (id: string) => boolean;
  toggle: (id: string) => void;
  descendantIds: (id: string) => string[];
  childrenState: (id: string) => boolean | "indeterminate";
  toggleChildren: (id: string) => void;
  /** Collapses a selection to its top-most members (descendants move along with their ancestor). */
  topMost: (ids: Iterable<string>) => string[];
  canDrop: (ids: string[], targetId: string) => boolean;
  move: (ids: string[], targetId: string) => Promise<void>;
};

export const TreeSelectionKey: InjectionKey<TreeSelection> = Symbol("TreeSelection");

function buildIndex(tree: TreeItem[]): Map<string, TreeIndexEntry> {
  const map = new Map<string, TreeIndexEntry>();
  const walk = (items: TreeItem[], parentId: string | null) => {
    for (const item of items) {
      map.set(item.id, { item, parentId });
      walk(item.children ?? [], item.id);
    }
  };
  walk(tree, null);
  return map;
}

export function createTreeSelection(
  tree: Ref<TreeItem[] | null | undefined>,
  showItems: Ref<boolean>,
  onMove: (ids: string[], targetId: string) => Promise<void>
): TreeSelection {
  const active = ref(false);
  const selected = ref(new Set<string>());
  const dragging = ref<string[]>([]);
  const dropTarget = ref<string | null>(null);
  const moving = ref(false);

  const index = computed(() => buildIndex(tree.value ?? []));

  // Drop selections of entities that disappeared after a refresh.
  watch(index, idx => {
    const next = new Set([...selected.value].filter(id => idx.has(id)));
    if (next.size !== selected.value.size) selected.value = next;
  });

  function setSelected(next: Set<string>) {
    selected.value = next;
  }

  function enable() {
    active.value = true;
  }

  function disable() {
    active.value = false;
    setSelected(new Set());
  }

  function isSelected(id: string) {
    return selected.value.has(id);
  }

  function toggle(id: string) {
    const next = new Set(selected.value);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    setSelected(next);
  }

  function descendantIds(id: string): string[] {
    const out: string[] = [];
    const walk = (items: TreeItem[]) => {
      for (const c of items) {
        if (!showItems.value && c.type !== "location") continue;
        out.push(c.id);
        walk(c.children ?? []);
      }
    };
    walk(index.value.get(id)?.item.children ?? []);
    return out;
  }

  function childrenState(id: string): boolean | "indeterminate" {
    const ids = descendantIds(id);
    if (ids.length === 0) return false;
    const count = ids.filter(i => selected.value.has(i)).length;
    if (count === 0) return false;
    if (count === ids.length) return true;
    return "indeterminate";
  }

  function toggleChildren(id: string) {
    const ids = descendantIds(id);
    const next = new Set(selected.value);
    if (childrenState(id) === true) {
      ids.forEach(i => next.delete(i));
    } else {
      ids.forEach(i => next.add(i));
    }
    setSelected(next);
  }

  function isAncestor(ancestorId: string, id: string): boolean {
    let cur = index.value.get(id)?.parentId ?? null;
    while (cur) {
      if (cur === ancestorId) return true;
      cur = index.value.get(cur)?.parentId ?? null;
    }
    return false;
  }

  function topMost(ids: Iterable<string>): string[] {
    const set = new Set(ids);
    return [...set].filter(id => {
      let cur = index.value.get(id)?.parentId ?? null;
      while (cur) {
        if (set.has(cur)) return false;
        cur = index.value.get(cur)?.parentId ?? null;
      }
      return true;
    });
  }

  function canDrop(ids: string[], targetId: string): boolean {
    if (ids.length === 0 || !index.value.has(targetId)) return false;
    let anyMoves = false;
    for (const id of ids) {
      // can't drop onto itself or into its own subtree
      if (id === targetId || isAncestor(id, targetId)) return false;
      const entry = index.value.get(id);
      // items must always have a parent; locations can't be moved to root here anyway
      if (entry?.parentId !== targetId) anyMoves = true;
    }
    return anyMoves;
  }

  async function move(ids: string[], targetId: string) {
    const toMove = topMost(ids).filter(id => index.value.get(id)?.parentId !== targetId);
    if (!canDrop(toMove, targetId)) return;
    moving.value = true;
    try {
      await onMove(toMove, targetId);
    } finally {
      moving.value = false;
    }
  }

  return {
    active,
    selected,
    dragging,
    dropTarget,
    moving,
    index,
    showItems,
    enable,
    disable,
    isSelected,
    toggle,
    descendantIds,
    childrenState,
    toggleChildren,
    topMost,
    canDrop,
    move,
  };
}
