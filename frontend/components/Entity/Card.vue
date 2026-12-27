<template>
  <Card>
    <NuxtLink :to="entityPath(entity.id)" class="group/entity-card transition duration-300">
      <div
        :class="{
          'p-4': !dense,
          'px-3 py-2': dense,
        }"
      >
        <h2 class="flex items-center justify-between gap-2">
          <div class="relative size-6">
            <div
              class="absolute inset-0 flex items-center justify-center transition-transform duration-300 group-hover/entity-card:-rotate-90"
            >
              <component
                :is="entityIcon(entity.entityType?.icon, !!entity.entityType?.isLocation)"
                class="size-6 group-hover/entity-card:hidden"
                :style="entity.entityType?.color ? { color: entity.entityType.color } : undefined"
              />
              <MdiArrowUp class="hidden size-6 group-hover/entity-card:block" />
            </div>
          </div>
          <span class="mx-auto">
            {{ entity.name }}
          </span>
          <Badge :class="{ 'opacity-0': !hasCount }">
            {{ count }}
          </Badge>
        </h2>
      </div>
    </NuxtLink>
  </Card>
</template>

<script lang="ts" setup>
  import type { EntityOut, EntitySummary } from "~~/lib/api/types/data-contracts";
  import MdiArrowUp from "~icons/mdi/arrow-down";
  import { Card } from "@/components/ui/card";
  import { Badge } from "@/components/ui/badge";
  import { entityIcon } from "~/lib/icons";
  import { entityPath } from "~/lib/entities";

  const props = defineProps({
    entity: {
      type: Object as () => EntitySummary | EntityOut,
      required: true,
    },
    dense: {
      type: Boolean,
      default: false,
    },
  });

  const hasCount = computed(() => {
    return !!(props.entity as EntitySummary).itemCount;
  });

  const count = computed(() => {
    return hasCount.value ? (props.entity as EntitySummary).itemCount : undefined;
  });
</script>
