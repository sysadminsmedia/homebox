<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { useTreeState } from "~~/components/Location/Tree/tree-state";
  import MdiCollapseAllOutline from "~icons/mdi/collapse-all-outline";
  import MdiExpandAllOutline from "~icons/mdi/expand-all-outline";
  import MdiPackageVariant from "~icons/mdi/package-variant";

  import { Button, ButtonGroup } from "@/components/ui/button";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import type { EntitySummary, TreeItem } from "~/lib/api/types/data-contracts";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import LocationTreeRoot from "~/components/Location/Tree/Root.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import LocationSelector from "~/components/Location/Selector.vue";
  import { toast } from "@/components/ui/sonner";
  import { createTreeSelection, TreeSelectionKey } from "~/components/Location/Tree/tree-selection";
  import MdiClose from "~icons/mdi/close";

  const { t } = useI18n();

  // TODO: eventually move to https://reka-ui.com/docs/components/tree#draggable-sortable-tree

  definePageMeta({
    middleware: ["auth"],
  });

  useHead({
    title: "HomeBox | " + t("menu.locations"),
  });

  const api = useUserApi();

  const { data: tree, refresh } = useAsyncData(async () => {
    const { data, error } = await api.items.getTree({
      withItems: true,
    });

    if (error) {
      return [];
    }

    return data;
  });

  const locationTreeId = "locationTree";
  const showItemsKey = "showItems";

  const treeState = useTreeState(locationTreeId);
  const showItems = ref(true);

  // ---- selection / drag & drop moving ----
  const selection = createTreeSelection(tree, showItems, async (ids, targetId) => {
    const target = selection.index.value.get(targetId)?.item;
    // Sequential on purpose: concurrent writes make SQLite fail with SQLITE_BUSY.
    let ok = 0;
    let failed = 0;
    for (const id of ids) {
      const { error } = await api.items.patch(id, { id, parentId: targetId });
      if (error) failed++;
      else ok++;
    }

    await refresh();

    if (ok > 0) {
      toast.success(t("locations.move.moved", { count: ok, target: target?.name ?? "" }));
      // the moved entities should be visible at their new place
      if (target) treeState.value[target.id.replace(/-/g, "").substring(0, 8)] = true;
      const next = new Set(selection.selected.value);
      ids.forEach(id => next.delete(id));
      selection.selected.value = next;
    }
    if (failed > 0) {
      toast.error(t("locations.move.failed", { count: failed }));
    }
  });
  provide(TreeSelectionKey, selection);

  const moveTarget = ref<EntitySummary | null>(null);
  watch(moveTarget, async target => {
    if (!target) return;
    const ids = selection.topMost(selection.selected.value);
    if (!selection.canDrop(ids, target.id)) {
      toast.error(t("locations.move.invalid_target"));
    } else {
      await selection.move(ids, target.id);
    }
    moveTarget.value = null;
  });

  function onKeydown(e: KeyboardEvent) {
    if (e.key === "Escape" && selection.active.value) selection.disable();
  }
  onMounted(() => window.addEventListener("keydown", onKeydown));
  onBeforeUnmount(() => window.removeEventListener("keydown", onKeydown));

  const route = useRouter();

  onMounted(() => {
    // set tree state from query params
    const query = route.currentRoute.value.query;

    if (query && query[locationTreeId]) {
      console.debug("setting tree state from query params");
      const data = JSON.parse(query[locationTreeId] as string);

      for (const key in data) {
        treeState.value[key] = data[key];
      }
    }

    if (query && query[showItemsKey] !== undefined) {
      showItems.value = query[showItemsKey] === "true";
    }
  });

  watch(
    treeState,
    () => {
      // Push the current state to the URL
      route.replace({
        query: {
          [locationTreeId]: JSON.stringify(treeState.value),
          [showItemsKey]: showItems.value.toString(),
        },
      });
    },
    { deep: true }
  );

  watch(showItems, () => {
    route.replace({
      query: {
        [locationTreeId]: JSON.stringify(treeState.value),
        [showItemsKey]: showItems.value.toString(),
      },
    });
  });

  function closeAll() {
    for (const key in treeState.value) {
      treeState.value[key] = false;
    }
  }

  function openItemChildren(items: TreeItem[]) {
    for (const item of items) {
      if (item.children.length > 0) {
        treeState.value[item.id.replace(/-/g, "").substring(0, 8)] = true;
        openItemChildren(item.children);
      }
    }
  }

  function openAll() {
    if (!tree.value) return;

    openItemChildren(tree.value);
  }
</script>

<template>
  <BaseContainer>
    <div class="mb-2 flex justify-between">
      <BaseSectionHeader> {{ $t("menu.locations") }} </BaseSectionHeader>
      <div>
        <TooltipProvider :delay-duration="0">
          <ButtonGroup>
            <Tooltip>
              <TooltipTrigger>
                <Button size="icon" variant="outline" data-pos="start" @click="openAll">
                  <MdiExpandAllOutline />
                </Button>
              </TooltipTrigger>
              <TooltipContent>
                <p>{{ $t("locations.expand_tree") }}</p>
              </TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger>
                <Button size="icon" variant="outline" data-pos="middle" @click="closeAll">
                  <MdiCollapseAllOutline />
                </Button>
              </TooltipTrigger>
              <TooltipContent>
                <p>{{ $t("locations.collapse_tree") }}</p>
              </TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger>
                <Button
                  size="icon"
                  :variant="showItems ? 'default' : 'outline'"
                  data-pos="end"
                  @click="showItems = !showItems"
                >
                  <MdiPackageVariant />
                </Button>
              </TooltipTrigger>
              <TooltipContent>
                <p>{{ showItems ? $t("locations.hide_items") : $t("locations.show_items") }}</p>
              </TooltipContent>
            </Tooltip>
          </ButtonGroup>
        </TooltipProvider>
      </div>
    </div>
    <div
      v-if="selection.active.value"
      class="sticky top-2 z-10 mb-2 flex flex-wrap items-end gap-2 rounded-md border bg-background p-2 shadow-sm"
    >
      <div class="flex items-center gap-2 self-center">
        <Button size="icon" variant="ghost" :aria-label="$t('locations.move.cancel')" @click="selection.disable()">
          <MdiClose />
        </Button>
        <span class="text-sm font-medium">
          {{ $t("locations.move.selected_count", { count: selection.selected.value.size }) }}
        </span>
      </div>
      <p class="hidden flex-1 self-center text-xs text-muted-foreground md:block">
        {{ $t("locations.move.drag_hint") }}
      </p>
      <div class="w-full sm:w-72">
        <LocationSelector
          v-model="moveTarget"
          :class="{ 'pointer-events-none opacity-50': selection.selected.value.size === 0 || selection.moving.value }"
        />
      </div>
    </div>
    <BaseCard>
      <div class="p-2" :class="{ 'pointer-events-none opacity-70': selection.moving.value }">
        <LocationTreeRoot
          v-if="tree && Array.isArray(tree)"
          :locs="tree"
          :tree-id="locationTreeId"
          :show-items="showItems"
        />
      </div>
    </BaseCard>
  </BaseContainer>
</template>
