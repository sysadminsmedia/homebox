<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import MdiClose from "~icons/mdi/close";
  import type { FilterChip, ToggleFilter } from "~/lib/search-filters";

  defineProps<{ chips: FilterChip[] }>();

  defineEmits<{
    (e: "remove", chip: FilterChip): void;
    (e: "clear"): void;
  }>();

  const { t } = useI18n();

  const toggleLabels: Record<ToggleFilter, string> = {
    includeArchived: "items.include_archive",
    onlyWithPhoto: "items.only_with_photo",
    onlyWithoutPhoto: "items.only_without_photo",
    negateTags: "items.negate_tags",
    matchAllTags: "items.match_all_tags",
  };

  function label(chip: FilterChip): string {
    switch (chip.type) {
      case "query":
        return t("items.filters.query", { query: chip.text });
      case "image":
        return t("items.filters.image");
      case "location":
        return `${t("global.location")}: ${chip.text}`;
      case "tag":
        return `${t("items.filters.tag")}: ${chip.text}`;
      case "entityType":
        return `${t("global.entity_type")}: ${chip.text}`;
      case "insured":
        return t(chip.insured === "yes" ? "items.filters.insured_only" : "items.filters.uninsured_only");
      case "toggle":
        return t(toggleLabels[chip.toggle]);
      case "field":
        return `${chip.name}: ${chip.value}`;
    }
  }
</script>

<template>
  <ul
    v-if="chips.length"
    class="flex flex-wrap items-center gap-2 py-2"
    :aria-label="$t('items.filters.active_filters')"
  >
    <li v-for="chip in chips" :key="chip.key" class="max-w-full">
      <button
        type="button"
        class="flex min-h-8 max-w-full items-center gap-1 rounded-full bg-secondary py-1 pl-3 pr-2 text-sm text-secondary-foreground"
        :aria-label="$t('items.filters.remove', { name: label(chip) })"
        @click="$emit('remove', chip)"
      >
        <span class="truncate">{{ label(chip) }}</span>
        <MdiClose class="size-4 shrink-0" aria-hidden="true" />
      </button>
    </li>
    <li>
      <button type="button" class="min-h-8 rounded-full border px-3 py-1 text-sm font-medium" @click="$emit('clear')">
        {{ $t("items.filters.clear_all") }}
      </button>
    </li>
  </ul>
</template>
