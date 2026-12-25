<script setup lang="ts">
  import type { Table as TableType } from "@tanstack/vue-table";
  import { useI18n } from "vue-i18n";
  import { Button } from "@/components/ui/button";
  import type { EntitySummary } from "~/lib/api/types/data-contracts";
  import { getSelectedItems, needsArchiveChange } from "~/lib/item-selection";
  import MdiArchive from "~icons/mdi/archive";
  import MdiArchiveArrowUp from "~icons/mdi/archive-arrow-up";
  import MdiClose from "~icons/mdi/close";
  import MdiDelete from "~icons/mdi/delete";
  import MdiMapMarkerOutline from "~icons/mdi/map-marker-outline";
  import MdiTagOutline from "~icons/mdi/tag-outline";

  const props = defineProps<{
    table: TableType<EntitySummary>;
    /** How many items match, across every page. */
    total: number;
    /** Whether selection can reach past the listed page. */
    canSelectAll: boolean;
    selectingAll: boolean;
    /** Set while the listed entries are not on screen. Stays mounted, so a running action still reports. */
    hidden?: boolean;
  }>();

  const emit = defineEmits<{
    (e: "select-all" | "refresh"): void;
  }>();

  const { t } = useI18n();
  const { busy, setArchived, deleteItems, changeLocation, changeTags } = useItemBulkActions();

  const selected = computed(() => getSelectedItems(props.table));
  const canArchive = computed(() => needsArchiveChange(selected.value, true).length > 0);
  const canRestore = computed(() => needsArchiveChange(selected.value, false).length > 0);

  const done = () => {
    props.table.resetRowSelection();
    props.table.resetExpanded();
    emit("refresh");
  };

  const run = async (action: Promise<boolean>) => {
    if (await action) {
      done();
    }
  };

  // Until every match is loaded, an action would only reach part of what was asked for.
  const blocked = computed(() => busy.value || props.selectingAll);

  const actionClass = "h-auto min-h-11 flex-1 basis-0 flex-col gap-1 whitespace-normal px-1 py-1 text-xs";
</script>

<template>
  <div v-if="!hidden && selected.length > 0">
    <!-- keeps the end of the list reachable above the fixed bar -->
    <div class="h-40" aria-hidden="true" />
    <div
      role="region"
      :aria-label="t('components.item.view.bulk_bar.label')"
      class="fixed inset-x-0 bottom-[max(var(--bottom-nav-height),env(safe-area-inset-bottom,0px))] z-30 px-2"
      data-no-pull-refresh
    >
      <div class="mx-auto mb-2 max-w-xl rounded-lg border bg-background p-2 text-foreground shadow-lg">
        <div class="flex flex-wrap items-center gap-2">
          <span class="px-1 text-sm font-medium" aria-live="polite">
            {{ t("components.item.view.bulk_bar.selected", { count: selected.length }) }}
          </span>
          <Button
            v-if="!table.getIsAllPageRowsSelected()"
            size="sm"
            variant="link"
            class="px-1"
            @click="table.toggleAllPageRowsSelected(true)"
          >
            {{ t("components.item.view.bulk_bar.select_page") }}
          </Button>
          <Button
            v-if="canSelectAll && selected.length < total"
            size="sm"
            variant="link"
            class="px-1"
            :disabled="selectingAll"
            @click="emit('select-all')"
          >
            {{ t("components.item.view.bulk_bar.select_all_matching", { count: total }) }}
          </Button>
          <div class="grow" />
          <Button
            size="icon"
            variant="ghost"
            :aria-label="t('components.item.view.bulk_bar.clear')"
            @click="table.resetRowSelection()"
          >
            <MdiClose class="size-5" />
          </Button>
        </div>
        <div class="mt-1 flex gap-1">
          <Button
            v-write-guard
            variant="outline"
            :class="actionClass"
            :disabled="blocked"
            @click="changeLocation(selected, done)"
          >
            <MdiMapMarkerOutline class="size-4" />
            {{ t("components.item.view.bulk_bar.move") }}
          </Button>
          <Button
            v-write-guard
            variant="outline"
            :class="actionClass"
            :disabled="blocked"
            @click="changeTags(selected, done)"
          >
            <MdiTagOutline class="size-4" />
            {{ t("components.item.view.bulk_bar.tag") }}
          </Button>
          <Button
            v-if="canArchive"
            v-write-guard
            variant="outline"
            :class="actionClass"
            :disabled="blocked"
            @click="run(setArchived(selected, true))"
          >
            <MdiArchive class="size-4" />
            {{ t("components.item.view.bulk_bar.archive") }}
          </Button>
          <Button
            v-if="canRestore"
            v-write-guard
            variant="outline"
            :class="actionClass"
            :disabled="blocked"
            @click="run(setArchived(selected, false))"
          >
            <MdiArchiveArrowUp class="size-4" />
            {{ t("components.item.view.bulk_bar.restore") }}
          </Button>
          <Button
            v-write-guard
            variant="destructive"
            :class="actionClass"
            :disabled="blocked"
            @click="run(deleteItems(selected))"
          >
            <MdiDelete class="size-4" />
            {{ t("global.delete") }}
          </Button>
        </div>
      </div>
    </div>
  </div>
</template>
