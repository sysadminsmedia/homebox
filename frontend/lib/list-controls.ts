/** Search, sort and hide-empty for the location and tag trees. */

export type ListSort = "name" | "count";

export type ListNode<T> = { id: string; name: string; children: T[] };

/** `open` marks a branch that a search has to expand to show its match. */
export type PreparedNode<T> = T & {
  open?: boolean;
  children: PreparedNode<T>[];
};

export type PrepareOptions<T> = {
  query: string;
  sort: ListSort;
  hideEmpty: boolean;
  /** Items in the node and everything under it. */
  count: (node: T) => number;
  /** False for leaves that are not locations or tags; they are never hidden as empty. */
  isEntry?: (node: T) => boolean;
};

const collator = new Intl.Collator(undefined, {
  numeric: true,
  sensitivity: "base",
});

function fold(value: string): string {
  return value
    .normalize("NFD")
    .replace(/\p{Diacritic}/gu, "")
    .toLowerCase();
}

export function prepareTree<T extends ListNode<T>>(nodes: T[], options: PrepareOptions<T>): PreparedNode<T>[] {
  const { sort, hideEmpty, count, isEntry = () => true } = options;

  function compare(a: T, b: T): number {
    if (sort === "count") {
      const order = Number(isEntry(b)) - Number(isEntry(a)) || count(b) - count(a);
      if (order !== 0) {
        return order;
      }
    }
    return collator.compare(a.name, b.name);
  }

  function walk(list: T[], query: string): PreparedNode<T>[] {
    const result: PreparedNode<T>[] = [];
    for (const node of [...list].sort(compare)) {
      if (hideEmpty && isEntry(node) && count(node) === 0) {
        continue;
      }
      // A match keeps everything under it.
      const matched = query === "" || fold(node.name).includes(query);
      const children = walk(node.children ?? [], matched ? "" : query);
      if (!matched && children.length === 0) {
        continue;
      }
      result.push({ ...node, children, open: !matched });
    }
    return result;
  }

  return walk(nodes, fold(options.query.trim()));
}

export function countNodes<T extends ListNode<T>>(nodes: T[]): number {
  return nodes.reduce((total, node) => total + 1 + countNodes(node.children ?? []), 0);
}

/** The key under which a tree remembers that a node is open. */
export function treeStateKey(id: string): string {
  return id.replace(/-/g, "").substring(0, 8);
}

export type NamedEntry = { id: string; name: string; ancestors: string[] };

/** Every node of the tree sorted by name, each with the path that leads to it. */
export function entriesByName<T extends ListNode<T>>(nodes: T[]): NamedEntry[] {
  const entries: NamedEntry[] = [];
  function walk(list: T[], ancestors: string[]) {
    for (const node of list) {
      entries.push({ id: node.id, name: node.name, ancestors });
      walk(node.children ?? [], [...ancestors, node.id]);
    }
  }
  walk(nodes, []);
  return entries.sort((a, b) => collator.compare(a.name, b.name));
}

type TypedNode<T> = ListNode<T> & { type: string };

/**
 * How many items sit under each node of the location tree, by node id. An item
 * counts whatever its quantity.
 */
export function countTreeItems<T extends TypedNode<T>>(nodes: T[]): Map<string, number> {
  const counts = new Map<string, number>();
  function walk(node: T): number {
    let below = 0;
    for (const child of node.children ?? []) {
      below += walk(child) + (child.type === "location" ? 0 : 1);
    }
    counts.set(node.id, below);
    return below;
  }
  nodes.forEach(walk);
  return counts;
}

/** The location tree without its items. */
export function onlyLocations<T extends TypedNode<T>>(nodes: T[]): T[] {
  return nodes
    .filter(node => node.type === "location")
    .map(node => ({ ...node, children: onlyLocations(node.children ?? []) }));
}
