<script setup lang="ts">
  import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
  import { getIconComponent } from "~/lib/icons";
  import { getContrastTextColor } from "~/lib/utils";
  import type { Index } from "~~/lib/value/model";
  import type { ValueItem } from "~~/lib/api/types/data-contracts";

  defineProps<{
    index: Index;
    items: ValueItem[];
    money: (value: number) => string;
  }>();

  const emit = defineEmits<{ tag: [id: string] }>();

  const chipStyle = (color: string) => (color ? { backgroundColor: color, color: getContrastTextColor(color) } : {});
</script>

<template>
  <div class="overflow-x-auto">
    <Table class="min-w-[44rem]">
      <TableHeader>
        <TableRow>
          <TableHead>{{ $t("value.table.item") }}</TableHead>
          <TableHead>{{ $t("value.table.location") }}</TableHead>
          <TableHead>{{ $t("value.table.tags") }}</TableHead>
          <TableHead class="text-right">{{ $t("value.table.quantity") }}</TableHead>
          <TableHead class="text-right">{{ $t("value.table.value") }}</TableHead>
          <TableHead>{{ $t("value.table.as_of") }}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        <TableRow v-for="item in items" :key="item.id">
          <TableCell class="font-medium">
            <NuxtLink :to="`/item/${item.id}`" class="hover:underline">{{ item.name }}</NuxtLink>
          </TableCell>
          <TableCell class="text-muted-foreground">{{ index.locationPath(item.locationId) || "—" }}</TableCell>
          <TableCell>
            <div class="flex flex-wrap gap-1">
              <button
                v-for="id in item.tagIds.filter(t => index.tags.has(t))"
                :key="id"
                type="button"
                class="inline-flex items-center gap-1 rounded-full bg-secondary px-2 py-0.5 text-xs text-secondary-foreground"
                :style="chipStyle(index.tags.get(id)!.color)"
                :title="$t('value.filter_by', { name: index.tags.get(id)!.name })"
                @click="emit('tag', id)"
              >
                <component :is="getIconComponent(index.tags.get(id)!.icon)" class="size-3 shrink-0" />
                <span>{{ index.tags.get(id)!.name }}</span>
              </button>
            </div>
          </TableCell>
          <TableCell class="text-right">{{ item.quantity }}</TableCell>
          <!-- A blank estimate is not zero. -->
          <TableCell class="whitespace-nowrap text-right tabular-nums">{{
            item.value != null ? money(item.value) : "—"
          }}</TableCell>
          <TableCell class="whitespace-nowrap">{{ (item.asOf && fmtDate(item.asOf, "long")) || "—" }}</TableCell>
        </TableRow>
      </TableBody>
    </Table>
  </div>
</template>
