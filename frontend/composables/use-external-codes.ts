import { computed } from "vue";
import type { EntityOut, EntitySummary } from "~~/lib/api/types/data-contracts";
import { parseScanResult } from "./utils";

/** Mirrors the backend's column limit. */
export const EXTERNAL_CODE_MAX_LENGTH = 255;

/**
 * Whether a code is longer than the server stores. The limit counts UTF-8
 * bytes like the backend; the inputs' maxlength counts UTF-16 units, so a
 * non-ASCII code can pass maxlength and still be too long.
 */
export function externalCodeTooLong(code: string | null | undefined): boolean {
  return new TextEncoder().encode(normalizeExternalCode(code)).length > EXTERNAL_CODE_MAX_LENGTH;
}

export type ExternalCodeLookup = { status: "found"; entity: EntityOut } | { status: "not_found" } | { status: "error" };

/**
 * Trims whitespace and drops control characters, the same way the backend
 * does. Hardware scanners usually end a read with Enter (CR/LF) or Tab.
 */
export function normalizeExternalCode(code: string | null | undefined): string {
  // eslint-disable-next-line no-control-regex
  return (code ?? "").replace(/[\u0000-\u001F\u007F-\u009F]/g, "").trim();
}

/**
 * The externalCode to send when saving a whole entity from an edit form:
 * undefined (leave it alone) unless the user changed it, "" to clear it.
 * Sending the value loaded with the form would overwrite a code that was
 * assigned elsewhere in the meantime.
 */
export function externalCodeChange(current: string | null | undefined, loaded: string | null | undefined) {
  const next = normalizeExternalCode(current);
  return next === normalizeExternalCode(loaded) ? undefined : next;
}

export type HomeboxLinkKind = "item" | "location" | "tag" | "label" | "template" | "asset";

export type HomeboxLink = {
  kind: HomeboxLinkKind;
  /** Entity/tag/template ID, or the asset ID as written in the link. */
  id: string;
  /** Sanitized path, exactly what the default scanner navigates to. */
  path: string;
};

const UUID = "[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}";
// Pages with an ID that Homebox prints or shows QR codes for (also older
// "/label/" tag links and sub-pages such as /item/<id>/edit). Anything may
// come before them, so sub-path installs ("/homebox/item/…") match too.
const ENTITY_LINK = new RegExp(`/(item|location|tag|label|template)/(${UUID})(?:/[A-Za-z-]+)?/?$`);
const ASSET_LINK = /\/(a|assets)\/(\d+(?:-\d+)?)\/?$/;

/**
 * Whether a scanned value is a Homebox link, decided by the shape of its
 * path only (not the host), so labels printed under another address keep
 * working. Overview pages without an ID (/items, /home, …) are not matched:
 * those words are common on other sites.
 *
 * Only used while external codes are enabled; with the feature off the
 * scanner keeps the original rule of opening the path of any link.
 */
export function matchHomeboxLink(raw: string): HomeboxLink | null {
  const url = parseScanResult(normalizeExternalCode(raw));
  if (!url) return null;
  const path = url.pathname.replace(/[^a-zA-Z0-9-_/]/g, "");

  const entity = ENTITY_LINK.exec(path);
  if (entity) {
    return { kind: entity[1] as HomeboxLinkKind, id: entity[2]!.toLowerCase(), path };
  }
  const asset = ASSET_LINK.exec(path);
  if (asset) {
    return { kind: "asset", id: asset[2]!, path };
  }
  return null;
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
    // Nothing longer than the maximum can be stored, so it can't be found
    // (and the API would reject it as invalid instead of answering 404).
    if (!normalized || externalCodeTooLong(normalized)) {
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
