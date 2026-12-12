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
    // An item can sit somewhere other than in its parent: follow where it is stored.
    const { data: self } = await api.items.get(props.entityId);
    // Where it is stored, and where it is as an item: either can be the rack's way down to it.
    const [stored, own] = await Promise.all([
      self?.locationId ? api.items.fullpath(self.locationId) : null,
      api.items.fullpath(props.entityId),
    ]);
    const ids = [...(stored?.data ?? []), ...(own.data ?? [])].map(p => p.id);
    if (ids.length === 0) {
      return null;
    }
    // All the layouts at once, in their listed order.
    const loaded = await Promise.all((all ?? []).map(async l => ({ id: l.id, res: await api.layouts.get(l.id) })));
    const layouts = loaded.flatMap(({ id, res }) =>
      res.data ? [{ id, rackIds: res.data.placements.map(p => p.entityId) }] : []
    );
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
