<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { treeNodeHash, useTreeState } from "~/components/Entity/Tree/tree-state";
  import { filterTree, type TreeNode } from "~/components/Entity/Tree/filter";
  import MdiCollapseAllOutline from "~icons/mdi/collapse-all-outline";
  import MdiExpandAllOutline from "~icons/mdi/expand-all-outline";
  import MdiFilterOutline from "~icons/mdi/filter-outline";
  import { Button, ButtonGroup } from "@/components/ui/button";
  import { Checkbox } from "@/components/ui/checkbox";
  import { Label } from "@/components/ui/label";
  import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import EntityTreeRoot from "~/components/Entity/Tree/Root.vue";
  import { defaultType } from "~/lib/entities";
  import { entityIcon } from "~/lib/icons";

  const { t } = useI18n();

  // TODO: eventually move to https://reka-ui.com/docs/components/tree#draggable-sortable-tree

  definePageMeta({
    middleware: ["auth"],
  });

  useHead({
    title: "HomeBox | " + t("menu.tree"),
  });

  const { openDialog } = useDialog();
  const preferences = useViewPreferences();
  const typeStore = useEntityTypeStore();
  const treeStore = useEntityTreeStore();
  treeStore.refresh();

  // Also the query key, so links to the old locations page keep working
  const treeId = "locationTree";
  const treeState = useTreeState(treeId);

  const route = useRouter();

  onMounted(() => {
    // set tree state from query params
    const query = route.currentRoute.value.query[treeId];
    if (query) {
      Object.assign(treeState.value, JSON.parse(query as string));
    }
  });

  watch(
    treeState,
    () => {
      // Push the current state to the URL
      const open = Object.entries(treeState.value).filter(([, isOpen]) => isOpen);
      route.replace({
        query: open.length > 0 ? { [treeId]: JSON.stringify(Object.fromEntries(open)) } : {},
      });
    },
    { deep: true }
  );

  const hiddenTypes = computed(() => new Set(preferences.value.hiddenTreeTypes));
  const hiddenCount = computed(() => typeStore.allTypes.filter(type => hiddenTypes.value.has(type.id)).length);
  const nodes = computed(() => filterTree(treeStore.tree ?? [], hiddenTypes.value));

  function showType(id: string, show: boolean) {
    const others = preferences.value.hiddenTreeTypes.filter(hidden => hidden !== id);
    preferences.value.hiddenTreeTypes = show ? others : [...others, id];
  }

  // The first thing needs something to be in, unless its type stands on its own
  function createFirst() {
    openDialog(DialogID.CreateEntity, {
      params: { entityTypeId: defaultType(typeStore.allTypes, "standalone")?.id },
    });
  }

  function closeAll() {
    treeState.value = {};
  }

  function openAll() {
    const state: Record<string, boolean> = {};
    const open = (items: TreeNode[]) => {
      for (const item of items) {
        if (item.children.length > 0) {
          state[treeNodeHash(item.id)] = true;
          open(item.children);
        }
      }
    };
    open(nodes.value);
    treeState.value = state;
  }
</script>

<template>
  <BaseContainer>
    <div class="mb-2 flex justify-between">
      <BaseSectionHeader as="h1"> {{ $t("menu.tree") }} </BaseSectionHeader>
      <div class="flex gap-2">
        <Popover>
          <PopoverTrigger as-child>
            <Button :variant="hiddenCount > 0 ? 'default' : 'outline'">
              <MdiFilterOutline />
              {{ $t("tree.types") }}
              <span v-if="hiddenCount > 0">
                ({{ typeStore.allTypes.length - hiddenCount }}/{{ typeStore.allTypes.length }})
              </span>
            </Button>
          </PopoverTrigger>
          <PopoverContent align="end" class="z-40 max-h-96 w-64 overflow-y-auto p-0">
            <Label
              v-for="type in typeStore.allTypes"
              :key="type.id"
              class="flex cursor-pointer items-center gap-2 px-4 py-2 text-sm hover:bg-accent hover:text-accent-foreground"
            >
              <component
                :is="entityIcon(type.icon, type.isLocation)"
                class="size-4 shrink-0"
                :style="type.color ? { color: type.color } : undefined"
              />
              <span class="mr-auto min-w-0 truncate">{{ $t(type.name) }}</span>
              <Checkbox
                :model-value="!hiddenTypes.has(type.id)"
                @update:model-value="show => showType(type.id, show === true)"
              />
            </Label>
          </PopoverContent>
        </Popover>
        <TooltipProvider :delay-duration="0">
          <ButtonGroup>
            <Tooltip>
              <TooltipTrigger as-child>
                <Button
                  size="icon"
                  variant="outline"
                  data-pos="start"
                  :aria-label="$t('locations.expand_tree')"
                  @click="openAll"
                >
                  <MdiExpandAllOutline />
                </Button>
              </TooltipTrigger>
              <TooltipContent>
                <p>{{ $t("locations.expand_tree") }}</p>
              </TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger as-child>
                <Button
                  size="icon"
                  variant="outline"
                  data-pos="end"
                  :aria-label="$t('locations.collapse_tree')"
                  @click="closeAll"
                >
                  <MdiCollapseAllOutline />
                </Button>
              </TooltipTrigger>
              <TooltipContent>
                <p>{{ $t("locations.collapse_tree") }}</p>
              </TooltipContent>
            </Tooltip>
          </ButtonGroup>
        </TooltipProvider>
      </div>
    </div>
    <BaseCard>
      <div v-if="treeStore.tree" class="p-2">
        <EntityTreeRoot v-if="nodes.length > 0" :nodes="nodes" :tree-id="treeId" />
        <div v-else class="py-6 text-center text-sm text-muted-foreground" role="status" aria-live="polite">
          <p v-if="treeStore.tree.length > 0">{{ $t("tree.all_hidden") }}</p>
          <template v-else>
            <p>{{ $t("tree.empty") }}</p>
            <Button class="mt-3" variant="outline" size="sm" type="button" @click="createFirst">
              {{ $t("global.create") }}
            </Button>
          </template>
        </div>
      </div>
    </BaseCard>
  </BaseContainer>
</template>
