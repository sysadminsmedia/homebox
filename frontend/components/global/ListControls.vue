<script setup lang="ts">
  import { Input } from "@/components/ui/input";
  import { Label } from "@/components/ui/label";
  import { Switch } from "@/components/ui/switch";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import type { ListSort } from "~/lib/list-controls";

  defineProps<{ searchLabel: string; hideEmptyLabel: string }>();

  const query = defineModel<string>("query", { required: true });
  const sort = defineModel<ListSort>("sort", { required: true });
  const hideEmpty = defineModel<boolean>("hideEmpty", { required: true });
</script>

<template>
  <div class="mb-2 flex flex-wrap items-center gap-2">
    <Input v-model="query" type="search" :placeholder="searchLabel" :aria-label="searchLabel" class="w-full md:w-64" />
    <Select v-model="sort">
      <SelectTrigger class="w-44" :aria-label="$t('components.global.list_controls.sort')">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="name">{{ $t("components.global.list_controls.sort_name") }}</SelectItem>
        <SelectItem value="count">{{ $t("components.global.list_controls.sort_count") }}</SelectItem>
      </SelectContent>
    </Select>
    <Label class="flex cursor-pointer items-center gap-2">
      <Switch v-model="hideEmpty" />
      {{ hideEmptyLabel }}
    </Label>
  </div>
</template>
