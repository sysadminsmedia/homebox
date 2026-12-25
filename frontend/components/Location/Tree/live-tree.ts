import { ref } from "vue";
import type { TreeItem } from "~~/lib/api/types/data-contracts";

/**
 * Holds the location tree and reloads it whenever `subscribe` reports a change,
 * so entities created or moved elsewhere (another tab, the create dialog's
 * "create and add another", API clients) show up without a page reload.
 *
 * `load` returns null on failure, which keeps the last good tree; a thrown
 * error (e.g. the network is down) is treated the same way. Overlapping
 * refreshes are coalesced: a change that arrives mid-load triggers exactly one
 * more load afterwards, and a slow, older response can never overwrite a newer one.
 */
export function createLiveTree(load: () => Promise<TreeItem[] | null>, subscribe: (onChange: () => void) => void) {
  const tree = ref<TreeItem[] | null>(null);

  // whether the latest load failed (the last good tree stays on screen)
  const failed = ref(false);

  let pending: Promise<void> | null = null;
  let again = false;

  function refresh(): Promise<void> {
    if (pending) {
      again = true;
      return pending;
    }

    pending = (async () => {
      do {
        again = false;
        let data: TreeItem[] | null;
        try {
          data = await load();
        } catch {
          data = null;
        }
        failed.value = data === null;
        if (data) {
          tree.value = data;
        } else if (tree.value === null) {
          tree.value = [];
        }
      } while (again);
    })().finally(() => {
      pending = null;
    });

    return pending;
  }

  subscribe(() => {
    void refresh();
  });

  return { tree, refresh, failed };
}
