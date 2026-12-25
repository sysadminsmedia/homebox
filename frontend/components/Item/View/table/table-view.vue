<script setup lang="ts" generic="TValue">
  import MdiLoading from "~icons/mdi/loading";
  import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
  import DataTableExpandedRow from "./data-table-expanded-row.vue";
  import { FlexRender, type Column, type ColumnDef, type Table as TableType } from "@tanstack/vue-table";
  import type { EntitySummary } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    table: TableType<EntitySummary>;
    columns: ColumnDef<EntitySummary, TValue>[];
    loading?: boolean;
  }>();

  const UNLINKED_COLUMNS = ["select", "actions", "location"];

  // Every linked cell of a row points to the same page. Only one of them (the
  // name, or the first visible linked column if name is hidden) is exposed to
  // keyboard and screen reader users; the rest stay clickable for the mouse.
  const primaryLinkColumn = computed(() => {
    const visible = props.table.getVisibleLeafColumns().map(c => c.id);
    return visible.includes("name") ? "name" : visible.find(id => !UNLINKED_COLUMNS.includes(id));
  });

  const ariaSort = (column: Column<EntitySummary, unknown>) => {
    const s = column.getIsSorted();
    if (s === "asc") return "ascending";
    if (s === "desc") return "descending";
    return "none";
  };
</script>

<template>
  <Table class="w-full">
    <TableHeader>
      <TableRow v-for="headerGroup in table.getHeaderGroups()" :key="headerGroup.id">
        <TableHead
          v-for="header in headerGroup.headers"
          :key="header.id"
          :class="[
            'text-no-transform cursor-pointer bg-secondary text-sm text-secondary-foreground hover:bg-secondary/90',
            header.column.id === 'select' || header.column.id === 'actions' ? 'w-10 px-3 text-center' : '',
          ]"
          :aria-sort="ariaSort(header.column)"
        >
          <FlexRender
            v-if="!header.isPlaceholder"
            :render="header.column.columnDef.header"
            :props="header.getContext()"
          />
        </TableHead>
      </TableRow>
    </TableHeader>
    <TableBody>
      <template v-if="loading">
        <TableRow>
          <TableCell :colspan="columns.length" class="h-24 text-center">
            <div role="status" aria-live="polite" class="flex items-center justify-center gap-2 text-muted-foreground">
              <MdiLoading class="size-5 animate-spin" aria-hidden="true" />
              <span>{{ $t("components.item.selector.searching") }}</span>
            </div>
          </TableCell>
        </TableRow>
      </template>
      <template v-else-if="table.getRowModel().rows?.length">
        <template v-for="row in table.getRowModel().rows" :key="row.id">
          <TableRow :data-state="row.getIsSelected() ? 'selected' : undefined" data-list-row>
            <TableCell
              v-for="cell in row.getVisibleCells()"
              :key="cell.id"
              :href="
                !UNLINKED_COLUMNS.includes(cell.column.id)
                  ? `/${cell.row.original.entityType?.isLocation ? 'location' : 'item'}/${row.original.id}`
                  : undefined
              "
              :link-hidden="cell.column.id !== primaryLinkColumn"
              :link-label="
                cell.column.id === primaryLinkColumn && cell.column.id !== 'name' ? row.original.name : undefined
              "
              :class="cell.column.id === 'select' || cell.column.id === 'actions' ? 'w-10 px-3' : ''"
              :compact="cell.column.id === 'select' || cell.column.id === 'actions'"
            >
              <FlexRender :render="cell.column.columnDef.cell" :props="cell.getContext()" />
            </TableCell>
          </TableRow>
          <TableRow v-if="row.getIsExpanded()">
            <TableCell :colspan="row.getAllCells().length">
              <DataTableExpandedRow :item="row.original" />
            </TableCell>
          </TableRow>
        </template>
      </template>
      <template v-else>
        <TableRow>
          <TableCell :colspan="columns.length" class="h-24 text-center">
            <p>{{ $t("items.no_results") }}</p>
          </TableCell>
        </TableRow>
      </template>
    </TableBody>
  </Table>
</template>
