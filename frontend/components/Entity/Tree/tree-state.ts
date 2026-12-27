import { ref, type Ref } from "vue";

type TreeState = Record<string, boolean>;

const store: Record<string, Ref<TreeState>> = {};

export function newTreeKey(): string {
  return Math.random().toString(36).substring(2);
}

export function useTreeState(key: string): Ref<TreeState> {
  if (!store[key]) {
    store[key] = ref({});
  }

  return store[key];
}

/** Converts a UUID to a short hash */
export function treeNodeHash(id: string): string {
  return id.replace(/-/g, "").substring(0, 8);
}
