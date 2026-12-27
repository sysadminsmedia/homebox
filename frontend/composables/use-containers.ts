import fuzzysort from "fuzzysort";
import type { TreeItem } from "~~/lib/api/types/data-contracts";
import { capabilitiesOf } from "~~/lib/entities";

export interface FlatTreeItem {
  assetId: string;
  id: string;
  name: string;
  typeId: string;
  treeString: string;
}

/** Lists the tree with each entity's path, leaving out excludeId and everything in it. */
export function flattenTree(tree: TreeItem[], excludeId?: string): FlatTreeItem[] {
  const flat: FlatTreeItem[] = [];

  function add(items: TreeItem[], path: string) {
    for (const item of items) {
      if (item.id === excludeId) continue;
      const { assetId, id, name, typeId } = item;
      flat.push({ assetId, id, name, typeId, treeString: path + name });
      add(item.children, `${path}${name} > `);
    }
  }
  add(tree, "");

  return flat;
}

// Every container can be a parent, so there can be thousands
const MAX_RESULTS = 100;

export function filterContainers(search: string, containers: FlatTreeItem[]): FlatTreeItem[] {
  const isAssetIdSearch = search.startsWith("#");
  const query = isAssetIdSearch ? search.slice(1) : search;
  const keys = isAssetIdSearch ? ["assetId"] : ["name", "treeString"];

  return fuzzysort.go(query, containers, { keys, all: true, limit: MAX_RESULTS }).map(result => result.obj);
}

/** Everything that can contain others, starting with what stands on its own. */
export function useContainers(excludeId?: () => string | undefined) {
  const treeStore = useEntityTreeStore();
  const typeStore = useEntityTypeStore();
  void treeStore.ensureFetched();
  void typeStore.ensureFetched();

  return computed(() => {
    const capabilities = new Map(typeStore.allTypes.map(type => [type.id, capabilitiesOf(type)]));
    const containers = flattenTree(treeStore.tree ?? [], excludeId?.()).filter(
      item => capabilities.get(item.typeId)?.canContain
    );
    return [
      ...containers.filter(item => !capabilities.get(item.typeId)!.needsParent),
      ...containers.filter(item => capabilities.get(item.typeId)!.needsParent),
    ];
  });
}
