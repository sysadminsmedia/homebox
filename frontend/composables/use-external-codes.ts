import { computed } from "vue";
import type { EntityOut, EntitySummary } from "~~/lib/api/types/data-contracts";

/** Mirrors the backend's column limit. */
export const EXTERNAL_CODE_MAX_LENGTH = 255;

export type ExternalCodeLookup = { status: "found"; entity: EntityOut } | { status: "not_found" } | { status: "error" };

/**
 * Trims whitespace and drops control characters, the same way the backend
 * does. Hardware scanners usually end a read with Enter (CR/LF) or Tab.
 */
export function normalizeExternalCode(code: string | null | undefined): string {
  // eslint-disable-next-line no-control-regex
  return (code ?? "").replace(/[\u0000-\u001F\u007F-\u009F]/g, "").trim();
}

/** Route of an item's or location's detail page. */
export function entityPath(entity: Pick<EntitySummary, "id" | "entityType">): string {
  return entity.entityType?.isLocation ? `/location/${entity.id}` : `/item/${entity.id}`;
}

/**
 * External codes: pre-existing third-party QR codes, barcodes or asset tags
 * attached to items and locations. The feature is opt-in per collection; when
 * it is off every piece of UI built on this composable stays hidden.
 */
export function useExternalCodes() {
  const api = useUserApi();
  const { selectedCollection, ensureLoaded } = useCollections();
  ensureLoaded();

  const enabled = computed(() => selectedCollection.value?.externalCodesEnabled === true);

  async function lookup(code: string): Promise<ExternalCodeLookup> {
    const normalized = normalizeExternalCode(code);
    if (!normalized) {
      return { status: "not_found" };
    }

    try {
      const res = await api.items.lookupByExternalCode(normalized);
      if (!res.error && res.data?.id) {
        return { status: "found", entity: res.data };
      }
      if (res.status === 404) {
        return { status: "not_found" };
      }
      return { status: "error" };
    } catch (e) {
      console.error("external code lookup failed", e);
      return { status: "error" };
    }
  }

  return { enabled, lookup };
}
