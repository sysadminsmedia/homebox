<script setup lang="ts" generic="TData, TValue">
  import BaseCard from "@/components/Base/Card.vue";
  import type { ColumnDef, SortingState, VisibilityState, ExpandedState } from "@tanstack/vue-table";
  import {
    getCoreRowModel,
    getPaginationRowModel,
    getSortedRowModel,
    getExpandedRowModel,
    useVueTable,
  } from "@tanstack/vue-table";

  import { camelToSnakeCase, valueUpdater } from "@/lib/utils";

  import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import Button from "~/components/ui/button/Button.vue";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import MdiArrowDown from "~icons/mdi/arrow-down";
  import MdiArrowUp from "~icons/mdi/arrow-up";
  import Checkbox from "~/components/ui/checkbox/Checkbox.vue";
  import Label from "~/components/ui/label/Label.vue";
  import type { EntitySummary } from "~/lib/api/types/data-contracts";

  import TableView from "./table-view.vue";
  import CardView from "./card-view.vue";
  import DataTableControls from "./data-table-controls.vue";
  import BulkActionBar from "./bulk-action-bar.vue";
  import { matchesListing, pruneSelection, type ItemTableMeta } from "~/lib/item-selection";
  import { toast } from "~/components/ui/sonner";
  import { useI18n } from "vue-i18n";
  import type { Pagination } from "../pagination";
  import Switch from "~/components/ui/switch/Switch.vue";

  const props = defineProps<{
    columns: ColumnDef<EntitySummary, TValue>[];
    data: EntitySummary[];
    disableControls?: boolean;
    view: "table" | "card";
    locationFlatTree?: FlatTreeItem[];
    externalPagination?: Pagination;
    loading?: boolean;
  }>();

  const emit = defineEmits<{
    (e: "refresh"): void;
  }>();

  const { t } = useI18n();

  const preferences = useViewPreferences();
  const defaultPageSize = preferences.value.itemsPerTablePage;
  const tableHeadersData = preferences.value.tableHeaders;
  const defaultVisible = ["name", "quantity", "insured", "purchasePrice"];

  const tableHeaders = computed(() => {
    const hideable = props.columns.filter(c => c.enableHiding !== false);
    if (!tableHeadersData) {
      return hideable.map(c => ({
        value: c.id!,
        enabled: defaultVisible.includes(c.id ?? ""),
      }));
    }
    const existingIds = new Set<string>(tableHeadersData.map(h => h.value));
    const missing = hideable
      .filter(c => c.id && !existingIds.has(c.id))
      .map(c => ({
        value: c.id as keyof EntitySummary,
        enabled: defaultVisible.includes(c.id ?? ""),
      }));
    return [...tableHeadersData, ...missing];
  });

  const sorting = ref<SortingState>([]);
  const columnOrder = ref<string[]>([
    "select",
    ...(tableHeaders.value ? tableHeaders.value.map(h => h.value) : []),
    "actions",
  ]);
  const columnVisibility = ref<VisibilityState>(
    tableHeaders.value?.reduce((acc, h) => ({ ...acc, [h.value]: h.enabled }), {})
  );
  const rowSelection = ref<Record<string, boolean>>({});
  // Set while every match is selected, including the ones on unlisted pages.
  const allMatching = shallowRef<EntitySummary[] | null>(null);
  const selectingAll = ref(false);
  const expanded = ref<ExpandedState>({});
  const pagination = ref({
    pageIndex: 0,
    pageSize: defaultPageSize || 12,
  });

  watch(
    () => pagination.value.pageSize,
    newSize => {
      preferences.value.itemsPerTablePage = newSize;
    }
  );

  const table = useVueTable<EntitySummary>({
    manualPagination: !!props.externalPagination,
    // Selection follows the item, not its position, when the list changes underneath it.
    getRowId: row => row.id,
    meta: {
      allMatching: () => allMatching.value,
      selectionPending: () => selectingAll.value || !!props.loading,
    } satisfies ItemTableMeta,

    get data() {
      return props.data;
    },
    get columns() {
      return props.columns;
    },

    getCoreRowModel: getCoreRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getExpandedRowModel: getExpandedRowModel(),

    onSortingChange: updaterOrValue => valueUpdater(updaterOrValue, sorting),
    onColumnVisibilityChange: updaterOrValue => valueUpdater(updaterOrValue, columnVisibility),
    onRowSelectionChange: updaterOrValue => {
      allMatching.value = null;
      valueUpdater(updaterOrValue, rowSelection);
    },
    onExpandedChange: updaterOrValue => valueUpdater(updaterOrValue, expanded),
    onColumnOrderChange: updaterOrValue => valueUpdater(updaterOrValue, columnOrder),
    onPaginationChange: updaterOrValue => valueUpdater(updaterOrValue, pagination),

    state: {
      get sorting() {
        return sorting.value;
      },
      get columnVisibility() {
        return columnVisibility.value;
      },
      get rowSelection() {
        return rowSelection.value;
      },
      get expanded() {
        return expanded.value;
      },
      get columnOrder() {
        return columnOrder.value;
      },
      get pagination() {
        return pagination.value;
      },
    },
  });

  watch(
    () => props.data,
    data => {
      allMatching.value = null;
      rowSelection.value = pruneSelection(
        rowSelection.value,
        data.map(item => item.id)
      );
    }
  );

  const selectAll = async () => {
    const external = props.externalPagination;
    const fetchAllMatching = external?.fetchAllMatching;
    if (!fetchAllMatching) {
      table.toggleAllRowsSelected(true);
      return;
    }

    const data = props.data;
    const selection = rowSelection.value;
    const total = external.totalSize;
    selectingAll.value = true;
    let items: EntitySummary[] | null;
    try {
      items = await fetchAllMatching();
    } finally {
      selectingAll.value = false;
    }

    // The results or the selection changed while loading, so these may not be what the user sees.
    if (!items || data !== props.data || selection !== rowSelection.value) {
      return;
    }

    // Someone else changed the matches since they were listed: show the new ones before acting on them.
    if (!matchesListing(items, data, total)) {
      toast.error(t("components.item.view.bulk_bar.results_changed"));
      table.resetRowSelection();
      emit("refresh");
      return;
    }

    table.toggleAllPageRowsSelected(true);
    allMatching.value = items;
  };

  const persistHeaders = () => {
    const headers = table
      .getAllColumns()
      .filter(column => column.getCanHide())
      .map(h => ({
        value: h.id as keyof EntitySummary,
        enabled: h.getIsVisible(),
      }));

    preferences.value.tableHeaders = headers;
  };

  const moveHeader = (from: number, to: number) => {
    // Only allow moving between the first and last index (excluding 'select' and 'actions')
    const start = 1; // index of 'select'
    const end = columnOrder.value.length - 2; // index before 'actions'

    if (from < start || from > end || to < start || to > end || from === to) return;

    const order = [...columnOrder.value];
    const [moved] = order.splice(from, 1);
    order.splice(to, 0, moved!);
    columnOrder.value = order;

    persistHeaders();
  };

  const toggleHeader = (id: string) => {
    const header = table
      .getAllColumns()
      .filter(column => column.getCanHide())
      .find(h => h.id === id);
    if (header) {
      header.toggleVisibility();
    }

    persistHeaders();
  };

  const scrollToTop = () => {
    window.scrollTo({ top: 0, behavior: "smooth" });
  };

  watch(() => pagination.value.pageIndex, scrollToTop);
  watch(() => props.externalPagination?.page, scrollToTop);
</script>

<template>
  <div>
    <Dialog :dialog-id="DialogID.ItemTableSettings">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{ $t("components.item.view.table.table_settings") }}</DialogTitle>
        </DialogHeader>

        <div class="flex flex-col gap-4">
          <div v-if="props.view === 'table'" class="flex flex-col gap-2">
            <div>{{ $t("components.item.view.table.headers") }}</div>
            <div class="flex flex-col">
              <div
                v-for="(colId, i) in columnOrder.slice(1, columnOrder.length - 1)"
                :key="colId"
                class="flex flex-row items-center gap-1"
              >
                <Button
                  size="icon"
                  class="size-6"
                  variant="ghost"
                  :disabled="i === 0"
                  :aria-label="$t('global.move_up')"
                  @click="moveHeader(i + 1, i)"
                >
                  <MdiArrowUp />
                </Button>
                <Button
                  size="icon"
                  class="size-6"
                  variant="ghost"
                  :disabled="i === columnOrder.length - 3"
                  :aria-label="$t('global.move_down')"
                  @click="moveHeader(i + 1, i + 2)"
                >
                  <MdiArrowDown />
                </Button>
                <Checkbox
                  :id="colId"
                  :model-value="table.getColumn(colId)?.getIsVisible()"
                  @update:model-value="toggleHeader(colId)"
                />
                <label class="text-sm" :for="colId"> {{ $t(`items.${camelToSnakeCase(colId)}`) }} </label>
              </div>
            </div>
          </div>

          <div class="flex flex-col gap-2">
            <Label> {{ $t("components.item.view.table.rows_per_page") }} </Label>
            <Select :model-value="pagination.pageSize" @update:model-value="val => table.setPageSize(Number(val))">
              <SelectTrigger :aria-label="$t('components.item.view.table.rows_per_page')">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="12">12</SelectItem>
                <SelectItem :value="24">24</SelectItem>
                <SelectItem :value="48">48</SelectItem>
                <SelectItem :value="96">96</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div class="flex flex-col gap-2">
            <Label class="text-sm"> {{ $t("components.item.view.table.quick_actions") }} </Label>
            <Switch v-model="preferences.quickActions.enabled" />
          </div>
        </div>
      </DialogContent>
    </Dialog>
    <BaseCard v-if="props.view === 'table'">
      <div v-if="!props.disableControls && !props.loading" class="border-b p-3">
        <DataTableControls
          position="top"
          :table="table"
          :pagination="pagination"
          :data-length="data.length"
          :external-pagination="externalPagination"
        />
      </div>
      <div>
        <TableView :table="table" :columns="columns" :loading="props.loading" />
      </div>
      <div v-if="!props.disableControls && !props.loading" class="border-t p-3">
        <DataTableControls
          position="bottom"
          :table="table"
          :pagination="pagination"
          :data-length="data.length"
          :external-pagination="externalPagination"
        />
      </div>
    </BaseCard>
    <div v-else>
      <div v-if="!props.disableControls && !props.loading" class="pb-2">
        <DataTableControls
          position="top"
          :table="table"
          :pagination="pagination"
          :data-length="data.length"
          :external-pagination="externalPagination"
        />
      </div>
      <CardView
        :table="table"
        :location-flat-tree="locationFlatTree"
        :loading="props.loading"
        @refresh="$emit('refresh')"
      />
      <div v-if="!props.disableControls && !props.loading" class="pt-2">
        <DataTableControls
          position="bottom"
          :table="table"
          :pagination="pagination"
          :data-length="data.length"
          :external-pagination="externalPagination"
        />
      </div>
    </div>
    <BulkActionBar
      v-if="!props.disableControls"
      :table="table"
      :hidden="props.loading"
      :total="externalPagination ? externalPagination.totalSize : data.length"
      :can-select-all="!externalPagination || !!externalPagination.fetchAllMatching"
      :selecting-all="selectingAll"
      @select-all="selectAll"
      @refresh="$emit('refresh')"
    />
  </div>
</template>
