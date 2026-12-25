<script setup lang="ts">
  import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
  import type { ValueSnapshot } from "~~/lib/api/types/data-contracts";

  defineProps<{
    history: ValueSnapshot[];
    money: (value: number) => string;
  }>();
</script>

<template>
  <div class="rounded-lg border bg-card p-4 text-card-foreground shadow">
    <h2 class="mb-3 text-lg font-medium">{{ $t("value.history.title") }}</h2>
    <p v-if="history.length === 0" class="text-sm text-muted-foreground">{{ $t("value.history.empty") }}</p>
    <div v-else class="overflow-x-auto">
      <Table class="min-w-[28rem]">
        <TableHeader>
          <TableRow>
            <TableHead>{{ $t("value.history.date") }}</TableHead>
            <TableHead class="text-right">{{ $t("value.cards.total") }}</TableHead>
            <TableHead class="text-right">{{ $t("value.cards.count") }}</TableHead>
            <TableHead class="text-right">{{ $t("value.cards.household") }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="point in history" :key="String(point.date)">
            <TableCell class="whitespace-nowrap">{{ fmtDate(point.date, "long") || "—" }}</TableCell>
            <TableCell class="whitespace-nowrap text-right tabular-nums">{{ money(point.total) }}</TableCell>
            <TableCell class="whitespace-nowrap text-right tabular-nums">{{ point.itemCount }}</TableCell>
            <TableCell class="whitespace-nowrap text-right tabular-nums">
              {{ point.household != null ? money(point.household) : "—" }}
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </div>
  </div>
</template>
