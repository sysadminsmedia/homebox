<script setup lang="ts">
  import { Button } from "@/components/ui/button";
  import MdiMapMarker from "~icons/mdi/map-marker";
  import { layoutFor } from "~~/lib/layouts/focus";

  // A link that opens the layout page on the layout this entity is on, with its rack highlighted.
  // It shows only for an entity that sits (itself or inside one) on a rack of some layout.
  const props = defineProps<{ entityId: string }>();
  const api = useUserApi();

  const found = computedAsync(async () => {
    // A location that is itself a layout opens its own layout.
    const { data: all } = await api.layouts.getAll();
    if ((all ?? []).some(l => l.id === props.entityId)) {
      return { layoutId: props.entityId, rackId: null };
    }
    const path = await api.items.fullpath(props.entityId);
    const ids = path.data?.map(p => p.id) ?? [];
    if (ids.length === 0) {
      return null;
    }
    const layouts = [];
    for (const l of all ?? []) {
      const { data } = await api.layouts.get(l.id);
      if (data) {
        layouts.push({ id: l.id, rackIds: data.placements.map(p => p.entityId) });
      }
    }
    return layoutFor(ids, layouts);
  }, null);
</script>

<template>
  <Button v-if="found" variant="outline" class="w-9 md:w-auto" as-child data-show-on-layout>
    <NuxtLink
      :to="found.rackId ? `/layout?layout=${found.layoutId}&focus=${entityId}` : `/layout?layout=${found.layoutId}`"
    >
      <MdiMapMarker />
      <span class="hidden md:inline">{{ $t(found.rackId ? "layout.show_on" : "layout.open") }}</span>
    </NuxtLink>
  </Button>
</template>
