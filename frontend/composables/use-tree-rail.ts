import type { Ref } from "vue";
import { availableLetters, jumpIndex, scrollBelowHeader } from "~/lib/alphabet";
import { entriesByName, treeStateKey, type ListNode } from "~/lib/list-controls";

/** The A–Z jump rail over every entry of a tree, however deep. */
export function useTreeRail<T extends ListNode<T>>(
  tree: () => T[],
  expanded: Ref<Record<string, boolean>>,
  list: Ref<HTMLElement | null>
) {
  const entries = computed(() => entriesByName(tree()));
  const names = computed(() => entries.value.map(entry => entry.name));
  const available = computed(() => availableLetters(names.value));

  async function jumpTo(letter: string) {
    const entry = entries.value[jumpIndex(names.value, letter)];
    if (!entry) return;
    for (const id of entry.ancestors) expanded.value[treeStateKey(id)] = true;
    await nextTick();
    const row = list.value?.querySelector<HTMLElement>(`[data-rail-item="${CSS.escape(entry.id)}"]`);
    if (row) scrollBelowHeader(row);
  }

  return { available, jumpTo };
}
