<script setup lang="ts">
  import MdiFormatListBulleted from "~icons/mdi/format-list-bulleted";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import { Label } from "@/components/ui/label";
  import { Switch } from "@/components/ui/switch";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { PAGE_SIZES, RAIL_THRESHOLDS } from "~/lib/list-settings";

  const preferences = useViewPreferences();

  // Select values are strings.
  const pageSize = computed({
    get: () => String(preferences.value.itemsPerTablePage),
    set: value => (preferences.value.itemsPerTablePage = Number(value)),
  });
  const threshold = computed({
    get: () => String(preferences.value.alphabetRailThreshold),
    set: value => (preferences.value.alphabetRailThreshold = Number(value)),
  });
</script>

<template>
  <BaseCard plain-title>
    <template #title>
      <BaseSectionHeader>
        <MdiFormatListBulleted class="mr-2" aria-hidden="true" />
        <span>{{ $t("profile.lists.title") }}</span>
        <template #description>{{ $t("profile.lists.sub") }}</template>
      </BaseSectionHeader>
    </template>

    <div class="flex flex-col gap-4 px-4 pb-4">
      <div class="flex flex-col gap-1">
        <Label for="list-page-size">{{ $t("profile.lists.page_size") }}</Label>
        <Select v-model="pageSize">
          <SelectTrigger id="list-page-size" class="max-w-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="size in PAGE_SIZES" :key="size" :value="String(size)">{{ size }}</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div class="flex flex-col gap-1">
        <Label for="list-rail-threshold">{{ $t("profile.lists.rail_threshold") }}</Label>
        <Select v-model="threshold">
          <SelectTrigger id="list-rail-threshold" class="max-w-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="value in RAIL_THRESHOLDS" :key="value" :value="String(value)">
              {{ value === 0 ? $t("profile.lists.rail_off") : $t("profile.lists.rail_from", { count: value }) }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div class="flex flex-col gap-1">
        <Label for="card-subtitle">{{ $t("profile.lists.card_subtitle") }}</Label>
        <Select v-model="preferences.itemCardSubtitle">
          <SelectTrigger id="card-subtitle" class="max-w-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="none">{{ $t("profile.lists.subtitle_none") }}</SelectItem>
            <SelectItem value="assetId">{{ $t("items.asset_id") }}</SelectItem>
            <SelectItem value="boxCode">{{ $t("profile.lists.subtitle_box_code") }}</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <Label class="flex cursor-pointer items-center gap-2">
        <Switch v-model="preferences.hideBlankCardSubtitle" />
        {{ $t("profile.lists.hide_blank_subtitle") }}
      </Label>
    </div>
  </BaseCard>
</template>
