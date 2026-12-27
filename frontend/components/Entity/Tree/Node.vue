<script setup lang="ts">
  import { treeNodeHash, useTreeState } from "./tree-state";
  import type { TreeNode } from "./filter";
  import MdiChevronRight from "~icons/mdi/chevron-right";
  import MdiMapMarkerOutline from "~icons/mdi/map-marker-outline";
  import EntityTreeNode from "./Node.vue";
  import { entityIcon } from "~/lib/icons";
  import { getContrastTextColor } from "~/lib/utils";
  import { entityPath } from "~/lib/entities";

  const props = defineProps<{
    treeId: string;
    item: TreeNode;
  }>();

  const state = useTreeState(props.treeId);
  const treeStore = useEntityTreeStore();

  const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

  const sortedChildren = computed(() => [...props.item.children].sort((a, b) => collator.compare(a.name, b.name)));
  const hasChildren = computed(() => props.item.children.length > 0);
  const storedIn = computed(() => (props.item.locationId ? treeStore.names.get(props.item.locationId) : undefined));

  const nodeHash = computed(() => treeNodeHash(props.item.id));
  const openRef = computed({
    get() {
      return state.value[nodeHash.value] ?? false;
    },
    set(value: boolean) {
      state.value[nodeHash.value] = value;
    },
  });
</script>

<template>
  <div>
    <div
      class="flex items-center gap-1 rounded p-1"
      :class="{
        'cursor-pointer hover:bg-accent hover:text-accent-foreground': hasChildren,
      }"
      @click="openRef = !openRef"
    >
      <div
        class="mr-1 flex items-center justify-center rounded p-0.5"
        :class="{
          'hover:bg-accent hover:text-accent-foreground': hasChildren,
        }"
      >
        <div v-if="!hasChildren" class="size-6" />
        <div v-else class="group/node relative size-6" :data-swap="openRef">
          <div
            class="absolute inset-0 flex items-center justify-center transition-transform duration-300 group-data-[swap=true]/node:rotate-90"
          >
            <MdiChevronRight class="size-6" />
          </div>
        </div>
      </div>
      <div
        class="mr-1 flex size-5 shrink-0 items-center justify-center rounded-full"
        :class="{ 'opacity-50': item.muted }"
        :style="
          item.color
            ? { backgroundColor: item.color, color: getContrastTextColor(item.color) }
            : { backgroundColor: 'hsl(var(--accent))', color: 'hsl(var(--accent-foreground))' }
        "
      >
        <component :is="entityIcon(item.icon, item.type === 'location')" class="size-3" />
      </div>
      <NuxtLink
        class="text-lg hover:underline"
        :class="{ 'italic text-muted-foreground': item.muted }"
        :to="entityPath(item.id)"
        @click.stop
      >
        {{ item.name }}
      </NuxtLink>
      <NuxtLink
        v-if="storedIn"
        class="ml-2 inline-flex items-center gap-1 text-sm text-muted-foreground hover:underline"
        :to="entityPath(item.locationId!)"
        :title="$t('items.stored_in')"
        @click.stop
      >
        <MdiMapMarkerOutline class="size-4 shrink-0" />
        {{ storedIn }}
      </NuxtLink>
    </div>
    <div v-if="openRef" class="ml-4">
      <EntityTreeNode v-for="child in sortedChildren" :key="child.id" :item="child" :tree-id="treeId" />
    </div>
  </div>
</template>
