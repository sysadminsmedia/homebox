<template>
  <div class="flex min-h-0 flex-col gap-3">
    <ul v-if="containers.length > 0" class="flex max-h-24 shrink-0 flex-wrap gap-2 overflow-y-auto">
      <li v-for="container in containers" :key="container.id">
        <NuxtLink :to="entityPath(container.id, container.isLocation)" class="text-sm font-medium underline">
          {{ container.name }}
        </NuxtLink>
      </li>
    </ul>

    <p v-if="contents.length === 0" class="text-sm text-muted-foreground">{{ t("box_finder.match.empty") }}</p>
    <ul v-else class="min-h-0 overflow-y-auto overscroll-contain rounded-md border">
      <li v-for="entity in contents" :key="entity.id" class="border-b last:border-b-0">
        <NuxtLink
          :to="entityPath(entity.id, !!entity.entityType?.isLocation)"
          class="flex items-center gap-2 px-3 py-2 text-sm hover:bg-accent"
        >
          <MdiMapMarkerOutline v-if="entity.entityType?.isLocation" class="size-4 shrink-0" aria-hidden="true" />
          <MdiPackageVariant v-else class="size-4 shrink-0" aria-hidden="true" />
          <span class="min-w-0 grow truncate">{{ entity.name }}</span>
          <span v-if="entity.quantity > 1" class="shrink-0 text-muted-foreground">× {{ entity.quantity }}</span>
        </NuxtLink>
      </li>
    </ul>
  </div>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import type { ContainerRef } from "~~/lib/box-finder/resolve";
  import type { EntitySummary } from "~~/lib/api/types/data-contracts";
  import MdiMapMarkerOutline from "~icons/mdi/map-marker-outline";
  import MdiPackageVariant from "~icons/mdi/package-variant";

  defineProps<{
    containers: ContainerRef[];
    contents: EntitySummary[];
  }>();

  const { t } = useI18n();

  function entityPath(id: string, isLocation: boolean) {
    return isLocation ? `/location/${id}` : `/item/${id}`;
  }
</script>
