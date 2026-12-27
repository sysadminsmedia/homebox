import { defineStore } from "pinia";
import type { TreeItem } from "~~/lib/api/types/data-contracts";
import { createLiveTree } from "~/components/Entity/Tree/live-tree";

/** Every entity of the collection, nested by parent. */
export const useEntityTreeStore = defineStore("entityTree", () => {
  let loaded = false;

  const { tree, refresh } = createLiveTree(async () => {
    const { data, error } = await useUserApi().items.getTree({ allTypes: true });
    if (error) return null;
    loaded = true;
    return data;
  });

  let first: Promise<void> | null = null;
  const ensureFetched = async () => {
    if (loaded) return;
    first ??= refresh().finally(() => (first = null));
    await first;
  };

  const names = computed(() => {
    const names = new Map<string, string>();
    const add = (items: TreeItem[]) => {
      for (const item of items) {
        names.set(item.id, item.name);
        add(item.children);
      }
    };
    add(tree.value ?? []);
    return names;
  });

  return { tree, names, refresh, ensureFetched };
});
