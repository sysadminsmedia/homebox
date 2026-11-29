<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { useTreeState } from "./tree-state";
  import { TREE_DRAG_MIME, TreeSelectionKey } from "./tree-selection";
  import type { TreeItem } from "~~/lib/api/types/data-contracts";
  import MdiChevronRight from "~icons/mdi/chevron-right";
  import MdiMapMarker from "~icons/mdi/map-marker";
  import MdiPackageVariant from "~icons/mdi/package-variant";
  import MdiCheckboxMultipleMarked from "~icons/mdi/checkbox-multiple-marked";
  import MdiCheckboxMultipleBlankOutline from "~icons/mdi/checkbox-multiple-blank-outline";
  import MdiCheckboxMultipleMarkedOutline from "~icons/mdi/checkbox-multiple-marked-outline";
  import { Checkbox } from "@/components/ui/checkbox";
  import LocationTreeNode from "./Node.vue";

  type Props = {
    treeId: string;
    item: TreeItem;
    showItems?: boolean;
  };
  const props = withDefaults(defineProps<Props>(), {
    showItems: true,
  });

  const { t } = useI18n();

  const link = computed(() => {
    return props.item.type === "location" ? `/location/${props.item.id}` : `/item/${props.item.id}`;
  });

  const state = useTreeState(props.treeId);
  const selection = inject(TreeSelectionKey, null);

  const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

  const filteredChildren = computed(() => {
    const children = props.item.children ?? [];

    if (props.showItems) {
      return children;
    }

    return children.filter(child => child.type === "location");
  });

  const sortedChildren = computed(() => {
    return [...filteredChildren.value].sort((a, b) => collator.compare(a.name, b.name));
  });

  const hasChildren = computed(() => filteredChildren.value.length > 0);

  const openRef = computed({
    get() {
      return state.value[nodeHash.value] ?? false;
    },
    set(value: boolean) {
      state.value[nodeHash.value] = value;
    },
  });

  const nodeHash = computed(() => {
    // converts a UUID to a short hash
    return props.item.id.replace(/-/g, "").substring(0, 8);
  });

  // ---- selection ----
  const selecting = computed(() => selection?.active.value ?? false);
  const isSelected = computed(() => selection?.isSelected(props.item.id) ?? false);
  const childrenState = computed(() =>
    selection && hasChildren.value ? selection.childrenState(props.item.id) : false
  );

  function onIconClick() {
    if (!selection) return;
    if (!selection.active.value) selection.enable();
    selection.toggle(props.item.id);
  }

  // ---- drag & drop ----
  const isDragged = computed(() => selection?.dragging.value.includes(props.item.id) ?? false);
  const isDropTarget = computed(() => selection?.dropTarget.value === props.item.id);
  let expandTimer: ReturnType<typeof setTimeout> | null = null;

  function clearExpandTimer() {
    if (expandTimer) {
      clearTimeout(expandTimer);
      expandTimer = null;
    }
  }

  function makeDragImage(count: number): HTMLElement {
    const el = document.createElement("div");
    el.textContent = count === 1 ? props.item.name : t("locations.move.drag_count", { count });
    el.className = "rounded-md border bg-background px-3 py-1 text-sm font-medium text-foreground shadow";
    el.style.position = "absolute";
    el.style.top = "-1000px";
    document.body.appendChild(el);
    setTimeout(() => el.remove(), 0);
    return el;
  }

  function onDragStart(e: DragEvent) {
    if (!selection || !e.dataTransfer || selection.moving.value) {
      e.preventDefault();
      return;
    }
    const ids = isSelected.value ? selection.topMost(selection.selected.value) : [props.item.id];
    selection.dragging.value = ids;
    e.dataTransfer.effectAllowed = "move";
    e.dataTransfer.setData(TREE_DRAG_MIME, JSON.stringify(ids));
    e.dataTransfer.setData("text/plain", ids.length === 1 ? props.item.name : `${ids.length}`);
    e.dataTransfer.setDragImage(makeDragImage(ids.length), 10, 10);
  }

  function onDragEnd() {
    if (!selection) return;
    selection.dragging.value = [];
    selection.dropTarget.value = null;
    clearExpandTimer();
  }

  function onDragOver(e: DragEvent) {
    if (!selection || selection.dragging.value.length === 0) return;
    if (!selection.canDrop(selection.dragging.value, props.item.id)) {
      if (e.dataTransfer) e.dataTransfer.dropEffect = "none";
      return;
    }
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
    if (selection.dropTarget.value !== props.item.id) {
      selection.dropTarget.value = props.item.id;
      // auto-expand collapsed nodes while hovering
      clearExpandTimer();
      if (hasChildren.value && !openRef.value) {
        expandTimer = setTimeout(() => {
          if (selection.dropTarget.value === props.item.id) openRef.value = true;
        }, 700);
      }
    }
  }

  function onDragLeave(e: DragEvent) {
    if (!selection) return;
    const related = e.relatedTarget as Node | null;
    if (related && (e.currentTarget as HTMLElement).contains(related)) return;
    if (selection.dropTarget.value === props.item.id) selection.dropTarget.value = null;
    clearExpandTimer();
  }

  async function onDrop(e: DragEvent) {
    if (!selection) return;
    e.preventDefault();
    clearExpandTimer();
    const ids = [...selection.dragging.value];
    selection.dragging.value = [];
    selection.dropTarget.value = null;
    if (ids.length === 0) return;
    await selection.move(ids, props.item.id);
  }

  onBeforeUnmount(clearExpandTimer);
</script>

<template>
  <div>
    <div
      class="flex items-center gap-1 rounded p-1 transition-colors"
      :class="{
        'cursor-pointer hover:bg-accent hover:text-accent-foreground': hasChildren,
        'bg-primary/10': isSelected && !isDropTarget,
        'opacity-50': isDragged,
        'bg-primary/20 ring-2 ring-primary': isDropTarget,
      }"
      :draggable="selection ? 'true' : undefined"
      :aria-selected="selecting ? isSelected : undefined"
      @click="openRef = !openRef"
      @dragstart.stop="onDragStart"
      @dragend.stop="onDragEnd"
      @dragover.stop="onDragOver"
      @dragleave.stop="onDragLeave"
      @drop.stop="onDrop"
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

      <div v-if="selecting" class="flex size-5 items-center justify-center" @click.stop>
        <Checkbox
          :model-value="isSelected"
          :aria-label="t('locations.move.select_item', { name: item.name })"
          @update:model-value="selection?.toggle(item.id)"
        />
      </div>
      <button
        v-else-if="selection"
        type="button"
        class="flex size-5 items-center justify-center rounded hover:bg-primary/20"
        :title="t('locations.move.select_hint')"
        :aria-label="t('locations.move.select_item', { name: item.name })"
        @click.stop="onIconClick"
      >
        <MdiMapMarker v-if="item.type === 'location'" class="size-4" />
        <MdiPackageVariant v-else class="size-4" />
      </button>
      <template v-if="selecting || !selection">
        <MdiMapMarker v-if="item.type === 'location'" class="size-4" :class="{ 'text-muted-foreground': selecting }" />
        <MdiPackageVariant v-else class="size-4" :class="{ 'text-muted-foreground': selecting }" />
      </template>

      <NuxtLink class="text-lg hover:underline" :to="link" draggable="false" @click.stop>{{ item.name }} </NuxtLink>

      <button
        v-if="selecting && hasChildren"
        type="button"
        class="ml-1 flex items-center gap-1 rounded px-1 py-0.5 text-xs text-muted-foreground hover:bg-primary/20 hover:text-foreground"
        :title="childrenState === true ? t('locations.move.deselect_children') : t('locations.move.select_children')"
        :aria-label="
          childrenState === true ? t('locations.move.deselect_children') : t('locations.move.select_children')
        "
        @click.stop="selection?.toggleChildren(item.id)"
      >
        <MdiCheckboxMultipleMarked v-if="childrenState === true" class="size-4 text-primary" />
        <MdiCheckboxMultipleMarkedOutline v-else-if="childrenState === 'indeterminate'" class="size-4" />
        <MdiCheckboxMultipleBlankOutline v-else class="size-4" />
        <span class="hidden sm:inline">{{ t("locations.move.children") }}</span>
      </button>
    </div>
    <div v-if="openRef" class="ml-4">
      <LocationTreeNode
        v-for="child in sortedChildren"
        :key="child.id"
        :item="child"
        :tree-id="treeId"
        :show-items="showItems"
      />
    </div>
  </div>
</template>
