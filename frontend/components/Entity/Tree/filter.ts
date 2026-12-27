import type { TreeItem } from "~~/lib/api/types/data-contracts";

export type TreeNode = Omit<TreeItem, "children"> & { muted?: boolean; children: TreeNode[] };

/**
 * Leaves out the hidden types. A hidden entity with something shown inside it
 * stays, muted, so everything shown keeps its real place in the tree.
 */
export function filterTree(tree: TreeItem[], hiddenTypes: ReadonlySet<string>): TreeNode[] {
  if (hiddenTypes.size === 0) return tree;

  return tree.flatMap(item => {
    const children = filterTree(item.children, hiddenTypes);
    const muted = hiddenTypes.has(item.typeId);
    return muted && children.length === 0 ? [] : [{ ...item, children, muted }];
  });
}
