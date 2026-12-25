import { useI18n } from "vue-i18n";
import { toast } from "@/components/ui/sonner";
import type { EntityFieldData } from "~~/lib/api/types/data-contracts";
import { draftFrom, editorFields, isManagedName, splitManaged, type BoxDraft } from "~~/lib/box-code/fields";

/**
 * The Box Code of an edit page, held apart from the generic custom fields.
 * Every request that replaces the entry must take its field list from `fields`,
 * or the server deletes the pair.
 */
export function useBoxCodeEditor() {
  const { t } = useI18n();
  const { readOnly } = useConnectivity();
  const draft = ref<BoxDraft>(draftFrom({ code: "", raw: "" }));
  let duplicateIds = new Set<string>();
  let queue: Promise<unknown> = Promise.resolve();

  /** Takes the loaded entry's fields and returns the ones left for the generic editor. */
  function load(fields: EntityFieldData[] | null | undefined) {
    const { pair, others } = splitManaged(fields);
    draft.value = draftFrom(pair);
    duplicateIds = new Set(others.filter(f => isManagedName(f.name)).map(f => f.id));
    return others;
  }

  /** The field list to send, or nothing after telling the user why not. */
  function fields(others: EntityFieldData[]) {
    const result = editorFields(others, draft.value, duplicateIds);
    if (result.error) {
      toast.error(t(`box_code.error.${result.error}`));
      return null;
    }
    return result.fields;
  }

  // Saves replace the whole entry and are not transactional, so never two at once.
  function serially<T>(save: () => Promise<T>): Promise<T | undefined> {
    // Refused here, not when its turn comes: by then the server may be back, and
    // a change made offline must never be sent later.
    if (readOnly.value) {
      toast.error(t("offline.write_blocked"), { id: "offline-read-only" });
      return Promise.resolve(undefined);
    }
    const next = queue.then(save, save);
    queue = next.catch(() => {});
    return next;
  }

  return { draft, load, fields, serially };
}
