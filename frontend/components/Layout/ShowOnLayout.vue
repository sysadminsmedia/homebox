<script setup lang="ts">
  import { Button } from "@/components/ui/button";
  import MdiMapMarker from "~icons/mdi/map-marker";
  import { layoutRackOf } from "~~/lib/map/focus";
  import { mapSizeOf, rackBoxOf } from "~~/lib/map/mapFields";

  // A link that opens the layout page on the layout this entity is on, with its rack highlighted.
  // It shows only for an entity inside a rack of a layout: a top-level location with a size, whose child has a box.
  const props = defineProps<{ entityId: string }>();
  const api = useUserApi();

  const found = computedAsync(async () => {
    const path = await api.items.fullpath(props.entityId);
    const ids = path.data?.map(p => p.id) ?? [];
    // A top-level location that has a map size is itself a layout, and opens its own layout.
    if (ids.length === 1) {
      const { data: self } = await api.items.getLocation(props.entityId);
      return self && mapSizeOf(self) ? { layoutId: props.entityId, rackId: null } : null;
    }
    const top = layoutRackOf(ids);
    if (!top) {
      return null;
    }
    const { data: layout } = await api.items.getLocation(top.layoutId);
    const { data: rack } = await api.items.getLocation(top.rackId);
    return layout && rack && mapSizeOf(layout) && rackBoxOf(rack)
      ? { layoutId: top.layoutId, rackId: top.rackId }
      : null;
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
