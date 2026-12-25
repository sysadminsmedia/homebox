<template>
  <form class="flex min-h-0 flex-col gap-3" @submit.prevent="submit">
    <label class="text-sm font-medium" for="box-finder-target">{{ t("box_finder.picker.label") }}</label>
    <div class="flex gap-2">
      <Input
        id="box-finder-target"
        v-model="query"
        class="grow"
        autocomplete="off"
        autocapitalize="off"
        :placeholder="t('box_finder.picker.placeholder')"
      />
      <Button type="submit" :disabled="!query.trim()">{{ t("box_finder.picker.find") }}</Button>
    </div>
    <p class="text-xs text-muted-foreground">{{ t("box_finder.picker.hint") }}</p>
    <ul v-if="matches.length > 0" class="min-h-0 overflow-y-auto rounded-md border">
      <li v-for="location in matches" :key="location.id" class="border-b last:border-b-0">
        <button
          type="button"
          class="flex w-full items-center gap-2 px-3 py-2 text-left text-sm hover:bg-accent"
          @click="emit('select', { location: location.id })"
        >
          <MdiMapMarkerOutline class="size-4 shrink-0" aria-hidden="true" />
          <span class="min-w-0 grow truncate">{{ location.treeString }}</span>
        </button>
      </li>
    </ul>
  </form>
</template>

<script setup lang="ts">
  import { computed, ref } from "vue";
  import { useI18n } from "vue-i18n";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { filterLocations, useFlatLocations } from "@/composables/use-location-helpers";
  import MdiMapMarkerOutline from "~icons/mdi/map-marker-outline";

  const emit = defineEmits<{
    select: [query: Record<string, string>];
  }>();

  const { t } = useI18n();
  const locations = useFlatLocations();
  const query = ref("");

  const matches = computed(() => filterLocations(query.value.trim(), locations.value).slice(0, 30));

  function submit() {
    const code = query.value.trim();
    if (code) emit("select", { code });
  }
</script>
