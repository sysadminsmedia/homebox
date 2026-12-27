import { defineStore } from "pinia";
import type { EntityTypeSummary } from "~~/lib/api/types/data-contracts";
import { menuFirst } from "~/lib/entities";

// a new client each time, an old one keeps sending the collection it was made for
const fetchTypes = async () => {
  try {
    return await useUserApi().entityTypes.getAll();
  } catch {
    return { error: true, data: null };
  }
};

export const useEntityTypeStore = defineStore("entityTypes", {
  state: () => ({
    types: null as EntityTypeSummary[] | null,
    refreshPromise: null as Promise<void> | null,
  }),
  getters: {
    allTypes(state): EntityTypeSummary[] {
      return state.types ?? [];
    },
    menuTypes(state): EntityTypeSummary[] {
      return menuFirst((state.types ?? []).filter(t => typeof t.menuPosition === "number"));
    },
  },
  actions: {
    async ensureFetched() {
      if (this.types !== null) return;

      if (this.refreshPromise === null) {
        this.refreshPromise = this.refresh();
      }

      await this.refreshPromise;
    },

    async refresh() {
      if (this.refreshPromise !== null) return this.refreshPromise;

      this.refreshPromise = (async () => {
        // most pages need the types, so a failed request gets another go
        for (const delay of [500, 2000, null]) {
          const result = await fetchTypes();
          if (!result.error) {
            this.types = result.data ?? [];
            return;
          }
          if (delay === null) throw new Error("failed to load entity types");
          await new Promise(resolve => setTimeout(resolve, delay));
        }
      })();

      try {
        await this.refreshPromise;
      } finally {
        this.refreshPromise = null;
      }
    },

    async setMenu(ids: string[]) {
      const result = await useUserApi().entityTypes.setMenu(ids);
      if (!result.error) this.types = result.data;
      return result;
    },

    findById(id: string) {
      return (this.types ?? []).find(t => t.id === id) ?? null;
    },
  },
});

export default useEntityTypeStore;
