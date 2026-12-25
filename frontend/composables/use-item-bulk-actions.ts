import { useI18n } from "vue-i18n";
import { toast } from "~/components/ui/sonner";
import { useDialog } from "~/components/ui/dialog-provider";
import { DialogID } from "~/components/ui/dialog-provider/utils";
import { countLocations, needsArchiveChange, runSequentially } from "~/lib/item-selection";
import { itemWrites } from "~/lib/serial-queue";
import type { EntitySummary } from "~/lib/api/types/data-contracts";

// Shared by every caller so that two bulk runs can't interleave their writes.
const busy = ref(false);

export function useItemBulkActions() {
  const { t } = useI18n();
  const api = useUserApi();
  const confirm = useConfirm();
  const preferences = useViewPreferences();
  const { openDialog } = useDialog();

  const key = (name: string) => `components.item.view.table.dropdown.${name}`;

  /** Runs `action` unless another one is running. Resolves to false if nothing was mutated. */
  async function exclusively(action: () => Promise<boolean>): Promise<boolean> {
    if (busy.value) return false;
    busy.value = true;
    try {
      return await action();
    } finally {
      busy.value = false;
    }
  }

  async function confirmed(message: string) {
    const { isCanceled } = await confirm.open(message);
    return !isCanceled;
  }

  function withLocationNote(message: string, items: EntitySummary[], note: string) {
    const count = countLocations(items);
    return count > 0 ? `${message} ${t(key(note), { count })}` : message;
  }

  function write<T>(values: T[], fn: (value: T) => Promise<{ error?: unknown }>) {
    return itemWrites.run(() => runSequentially(values, fn));
  }

  function report(result: { succeeded: number; failed: number }, success: string) {
    if (result.failed > 0) {
      toast.error(t(key("bulk_failed"), { failed: result.failed, total: result.succeeded + result.failed }));
      return;
    }
    toast.success(t(key(success), { count: result.succeeded }));
  }

  function setArchived(items: EntitySummary[], archived: boolean) {
    const targets = needsArchiveChange(items, archived);
    return exclusively(async () => {
      if (targets.length === 0) return false;

      // Archiving a location hides it from the location pickers, so that is confirmed even for one.
      if (targets.length > 1 || (archived && countLocations(targets) > 0)) {
        const message = t(key(archived ? "archive_confirmation" : "restore_confirmation"), { count: targets.length });
        if (!(await confirmed(archived ? withLocationNote(message, targets, "archive_locations_note") : message))) {
          return false;
        }
      }

      report(
        await write(targets, item => api.items.patch(item.id, { id: item.id, archived })),
        archived ? "archive_success" : "restore_success"
      );
      return true;
    });
  }

  function deleteItems(items: EntitySummary[]) {
    return exclusively(async () => {
      const message =
        items.length > 1 || countLocations(items) > 0
          ? withLocationNote(
              t(key("delete_count_confirmation"), { count: items.length }),
              items,
              "delete_locations_note"
            )
          : t(key("delete_confirmation"));
      if (!(await confirmed(message))) return false;

      const result = await write(items, item => api.items.delete(item.id));
      if (result.failed > 0) report(result, "");
      return true;
    });
  }

  function duplicateItems(items: EntitySummary[], { confirmFirst = false } = {}) {
    return exclusively(async () => {
      if (confirmFirst && !(await confirmed(t(key("duplicate_confirmation"), { count: items.length })))) {
        return false;
      }

      const settings = preferences.value.duplicateSettings;
      const result = await write(items, item =>
        api.items.duplicate(item.id, {
          copyMaintenance: settings.copyMaintenance,
          copyAttachments: settings.copyAttachments,
          copyCustomFields: settings.copyCustomFields,
          copyPrefix: settings.copyPrefixOverride ?? t("items.duplicate.prefix"),
        })
      );
      if (result.failed > 0) report(result, "");
      return true;
    });
  }

  function changeLocation(items: EntitySummary[], onDone: () => void) {
    if (busy.value) return;
    openDialog(DialogID.ItemChangeDetails, { params: { items, changeLocation: true, onDone } });
  }

  function changeTags(items: EntitySummary[], onDone: () => void) {
    if (busy.value) return;
    openDialog(DialogID.ItemChangeDetails, { params: { items, addTags: true, removeTags: true, onDone } });
  }

  function changeBoxCode(items: EntitySummary[], onDone: () => void) {
    if (busy.value) return;
    openDialog(DialogID.ItemChangeDetails, { params: { items, changeBoxCode: true, onDone } });
  }

  return { busy, setArchived, deleteItems, duplicateItems, changeLocation, changeTags, changeBoxCode };
}
