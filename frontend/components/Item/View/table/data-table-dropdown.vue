<script setup lang="ts">
  import { MoreHorizontal } from "lucide-vue-next";
  import { Button } from "@/components/ui/button";
  import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuTrigger,
    DropdownMenuSeparator,
  } from "@/components/ui/dropdown-menu";
  import type { EntitySummary } from "~/lib/api/types/data-contracts";
  import type { Column, Table } from "@tanstack/vue-table";
  import { useI18n } from "vue-i18n";
  import { toast } from "~/components/ui/sonner";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { formatValueAsCsvField } from "~/lib/utils";
  import { getSelectedItems, isSelectionPending, needsArchiveChange, spansPages } from "~/lib/item-selection";

  const { t } = useI18n();
  const confirm = useConfirm();
  const { setArchived, deleteItems, duplicateItems, changeLocation, changeTags, changeBoxCode } = useItemBulkActions();
  const preferences = useViewPreferences();
  const { openDialog } = useDialog();
  const { isQuickPrintAvailable, quickPrintItems } = useQuickPrint();

  const isQuickPrinting = ref(false);

  async function handleQuickPrint(itemIds: string[]) {
    isQuickPrinting.value = true;
    try {
      const success = await quickPrintItems(itemIds);
      if (success) {
        toast.success(t("components.item.view.table.dropdown.quick_print_success"));
      } else {
        // Should not happen if isQuickPrintAvailable is true, but fallback to dialog
        openDialog(DialogID.PrintLabelTemplate, { params: { itemIds } });
      }
    } catch (e) {
      toast.error(t("components.item.view.table.dropdown.quick_print_failed"), { description: (e as Error).message });
    } finally {
      isQuickPrinting.value = false;
    }
  }

  const props = defineProps<{
    item?: EntitySummary;
    /** Set for the bulk menu, which acts on the table's selection. */
    multi?: {
      columns: Column<EntitySummary>[];
    };
    view: "table" | "card";
    table: Table<EntitySummary>;
  }>();

  const emit = defineEmits<{
    (e: "expand"): void;
    (e: "refresh"): void;
  }>();

  const resetSelection = () => {
    props.table.resetRowSelection();
    props.table.resetExpanded();
    emit("refresh");
  };

  const openMultiTab = async (items: EntitySummary[]) => {
    if (!preferences.value.shownMultiTabWarning) {
      // TODO: add warning with link to docs and just improve this
      const { isCanceled } = await confirm.open({
        message: t("components.item.view.table.dropdown.open_multi_tab_warning"),
        href: "https://homebox.software/en/user-guide/tips-tricks#open-multiple-items-in-new-tabs",
      });
      if (isCanceled) {
        return;
      }
      preferences.value.shownMultiTabWarning = true;
    }

    items.forEach(item => window.open(`/${item.entityType?.isLocation ? "location" : "item"}/${item.id}`, "_blank"));
  };

  const downloadCsv = (items: EntitySummary[], columns: Column<EntitySummary>[]) => {
    // get enabled columns
    const enabledColumns = columns.filter(c => c.id !== undefined && c.getIsVisible() && c.getCanHide()).map(c => c.id);

    // create CSV header (escaped)
    const header = enabledColumns.map(formatValueAsCsvField).join(",");

    // map each item to a row matching enabled columns order, escaping each field
    const rows = items.map(item =>
      enabledColumns.map(col => formatValueAsCsvField(item[col as keyof EntitySummary])).join(",")
    );

    const csv = [header, ...rows].join("\n");
    const blob = new Blob([csv], { type: "text/csv" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = "items.csv";
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  };

  const downloadJson = (items: EntitySummary[], columns: Column<EntitySummary>[]) => {
    // get enabled columns
    const enabledColumns = columns.filter(c => c.id !== undefined && c.getIsVisible() && c.getCanHide()).map(c => c.id);

    // map each item to an object with only enabled columns
    const data = items.map(item => {
      const obj: Record<string, unknown> = {};
      enabledColumns.forEach(col => {
        obj[col] = item[col as keyof EntitySummary] ?? null;
      });
      return obj;
    });

    const exportObj = {
      headers: enabledColumns,
      data,
    };

    const json = JSON.stringify(exportObj, null, 2);
    const blob = new Blob([json], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = "items.json";
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  };

  const targets = () => (props.multi ? getSelectedItems(props.table) : [props.item!]);
  const targetIds = () => targets().map(item => item.id);
  const isMultiPage = () => !!props.multi && spansPages(props.table);
  // The server renders at most this many labels at once.
  const MAX_PRINT_ENTRIES = 500;
  const canPrint = () => targets().length <= MAX_PRINT_ENTRIES;
  const canSetArchived = (archived: boolean) => needsArchiveChange(targets(), archived).length > 0;

  const run = async (action: Promise<boolean>) => {
    if (await action) {
      resetSelection();
    }
  };
</script>

<template>
  <DropdownMenu>
    <DropdownMenuTrigger as-child>
      <Button
        :disabled="!!multi && isSelectionPending(table)"
        :variant="view === 'table' ? 'ghost' : 'outline'"
        class="size-8 p-0 hover:bg-primary hover:text-primary-foreground"
      >
        <span class="sr-only">{{ t("components.item.view.table.dropdown.open_menu") }}</span>
        <MoreHorizontal class="size-4" />
      </Button>
    </DropdownMenuTrigger>
    <DropdownMenuContent align="end">
      <DropdownMenuLabel>{{ t("components.item.view.table.dropdown.actions") }}</DropdownMenuLabel>
      <DropdownMenuSeparator />
      <DropdownMenuItem v-if="item" as-child>
        <NuxtLink :to="`/${item.entityType?.isLocation ? 'location' : 'item'}/${item.id}`" class="hover:underline">
          {{ t("components.item.view.table.dropdown.view_item") }}
        </NuxtLink>
      </DropdownMenuItem>
      <DropdownMenuItem v-if="multi && !isMultiPage()" @click="openMultiTab(targets())">
        {{ t("components.item.view.table.dropdown.view_items") }}
      </DropdownMenuItem>
      <DropdownMenuItem v-if="view === 'table'" @click="$emit('expand')">
        {{ t("components.item.view.table.dropdown.toggle_expand") }}
      </DropdownMenuItem>
      <DropdownMenuSeparator />
      <!-- change location -->
      <DropdownMenuItem v-write-guard @click="changeLocation(targets(), resetSelection)">
        {{ t("components.item.view.table.dropdown.change_location") }}
      </DropdownMenuItem>
      <!-- change tags -->
      <DropdownMenuItem v-write-guard @click="changeTags(targets(), resetSelection)">
        {{ t("components.item.view.table.dropdown.change_tags") }}
      </DropdownMenuItem>
      <!-- box code -->
      <DropdownMenuItem v-write-guard @click="changeBoxCode(targets(), resetSelection)">
        {{ t("box_code.bulk.menu") }}
      </DropdownMenuItem>
      <!-- maintenance -->
      <!-- one unthrottled request per entry, so not offered beyond the listed page -->
      <DropdownMenuItem
        v-if="!isMultiPage()"
        v-write-guard
        @click="
          openDialog(DialogID.EditMaintenance, {
            params: { type: 'create', itemId: multi ? targetIds() : item!.id },
            onClose: result => {
              if (result) {
                toast.success(t('components.item.view.table.dropdown.create_maintenance_success'));
              }
            },
          })
        "
      >
        {{
          multi
            ? t("components.item.view.table.dropdown.create_maintenance_selected")
            : t("components.item.view.table.dropdown.create_maintenance_item")
        }}
      </DropdownMenuItem>
      <!-- duplicate -->
      <DropdownMenuItem v-write-guard @click="run(duplicateItems(targets(), { confirmFirst: isMultiPage() }))">
        {{
          multi
            ? t("components.item.view.table.dropdown.duplicate_selected")
            : t("components.item.view.table.dropdown.duplicate_item")
        }}
      </DropdownMenuItem>
      <!-- quick print (default template and server label printer configured) -->
      <DropdownMenuItem
        v-if="isQuickPrintAvailable && canPrint()"
        :disabled="isQuickPrinting"
        @click="handleQuickPrint(targetIds())"
      >
        {{
          multi
            ? t("components.item.view.table.dropdown.quick_print_selected")
            : t("components.item.view.table.dropdown.quick_print_item")
        }}
      </DropdownMenuItem>
      <!-- print labels (with dialog) -->
      <DropdownMenuItem
        v-if="canPrint()"
        @click="
          openDialog(DialogID.PrintLabelTemplate, {
            params: { itemIds: targetIds() },
          })
        "
      >
        {{
          multi
            ? t("components.item.view.table.dropdown.print_labels_selected")
            : t("components.item.view.table.dropdown.print_label_item")
        }}
      </DropdownMenuItem>
      <!-- archive / restore -->
      <DropdownMenuItem v-if="canSetArchived(true)" v-write-guard @click="run(setArchived(targets(), true))">
        {{
          multi
            ? t("components.item.view.table.dropdown.archive_selected")
            : t("components.item.view.table.dropdown.archive_item")
        }}
      </DropdownMenuItem>
      <DropdownMenuItem v-if="canSetArchived(false)" v-write-guard @click="run(setArchived(targets(), false))">
        {{
          multi
            ? t("components.item.view.table.dropdown.restore_selected")
            : t("components.item.view.table.dropdown.restore_item")
        }}
      </DropdownMenuItem>
      <!-- delete -->
      <DropdownMenuItem v-write-guard @click="run(deleteItems(targets()))">
        {{
          multi
            ? t("components.item.view.table.dropdown.delete_selected")
            : t("components.item.view.table.dropdown.delete_item")
        }}
      </DropdownMenuItem>
      <!-- download -->
      <DropdownMenuSeparator v-if="multi && view === 'table'" />
      <DropdownMenuItem v-if="multi && view === 'table'" @click="downloadCsv(targets(), multi.columns)">
        {{ t("components.item.view.table.dropdown.download_csv") }}
      </DropdownMenuItem>
      <DropdownMenuItem v-if="multi && view === 'table'" @click="downloadJson(targets(), multi.columns)">
        {{ t("components.item.view.table.dropdown.download_json") }}
      </DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>
</template>
