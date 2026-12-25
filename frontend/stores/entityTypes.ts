import { defineStore } from "pinia";
import type { EntityTypeSummary } from "~~/lib/api/types/data-contracts";
import { createLatestGuard } from "~~/lib/latest";

// a pull-to-refresh and the reload after an edit can overlap
const typesRequest = createLatestGuard();

export const useEntityTypeStore = defineStore("entityTypes", {
  state: () => ({
    types: null as EntityTypeSummary[] | null,
    client: useUserApi(),
    refreshPromise: null as Promise<void> | null,
  }),
  getters: {
    allTypes(state): EntityTypeSummary[] {
      return state.types ?? [];
    },
    locationTypes(state): EntityTypeSummary[] {
      return (state.types ?? []).filter(t => t.isLocation);
    },
    itemTypes(state): EntityTypeSummary[] {
      return (state.types ?? []).filter(t => !t.isLocation);
    },
  },
  actions: {
    async ensureFetched() {
      if (this.types !== null) return;

      if (this.refreshPromise === null) {
        this.refreshPromise = this.refresh().finally(() => {
          this.refreshPromise = null;
        });
      }

      await this.refreshPromise;
    },

    // Always asks again: a request already on its way may predate the edit that
    // the caller wants to see.
    async refresh() {
      const isLatest = typesRequest();
      const result = await this.client.entityTypes.getAll();
      if (result.error) throw result.error;
      if (isLatest()) {
        this.types = result.data ?? [];
      }
    },

    findById(id: string) {
      return (this.types ?? []).find(t => t.id === id) ?? null;
    },
  },
});

export default useEntityTypeStore;
