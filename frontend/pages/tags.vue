<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import MdiCollapseAllOutline from "~icons/mdi/collapse-all-outline";
  import MdiExpandAllOutline from "~icons/mdi/expand-all-outline";
  import { useTreeState } from "~~/components/Tag/Tree/tree-state";
  import { Button, ButtonGroup } from "@/components/ui/button";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import type { TagOut } from "~~/lib/api/types/data-contracts";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import TagTreeRoot from "~/components/Tag/Tree/Root.vue";
  import type { TagTreeItem } from "~/components/Tag/Tree/types";
  import { ServerEvent, onServerEvent } from "@/composables/use-server-events";
  import AlphabetJumpRail from "@/components/global/AlphabetJumpRail.vue";
  import ListControls from "@/components/global/ListControls.vue";
  import { countNodes, prepareTree, type ListSort } from "~/lib/list-controls";
  import { showAlphabetRail } from "~/lib/list-settings";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();

  useHead({
    title: "HomeBox | " + t("global.tags"),
  });

  const api = useUserApi();

  const {
    data: allTags,
    pending,
    refresh,
  } = useAsyncData(async () => {
    const { data, error } = await api.tags.getAll();

    if (error) {
      return [];
    }

    return data;
  });

  onDataRefresh(allTags, pending, async () => unwrap(await api.tags.getAll()));

  // Item counts change with both.
  onServerEvent(ServerEvent.EntityMutation, () => void refresh());
  onServerEvent(ServerEvent.TagMutation, () => void refresh());

  function buildTagTree(tags: TagOut[]): TagTreeItem[] {
    const nodes = new Map<string, TagTreeItem>();

    for (const tag of tags) {
      nodes.set(tag.id, {
        ...tag,
        children: [],
      });
    }

    const roots: TagTreeItem[] = [];

    for (const tag of tags) {
      const node = nodes.get(tag.id);

      if (!node) {
        continue;
      }

      const parent = tag.parentId ? nodes.get(tag.parentId) : undefined;

      if (parent && parent.id !== node.id) {
        parent.children.push(node);
      } else {
        roots.push(node);
      }
    }

    return roots;
  }

  const tree = computed(() => {
    if (!allTags.value || !Array.isArray(allTags.value)) {
      return [];
    }

    return buildTagTree(allTags.value);
  });

  const tagTreeId = "tagTree";
  const treeState = useTreeState(tagTreeId);

  // Kept across visits, like the tree's expanded state.
  const listQuery = useState("tags.query", () => "");
  const listSort = useState<ListSort>("tags.sort", () => "name");
  const hideEmpty = useState("tags.hideEmpty", () => false);

  const shownTree = computed(() =>
    prepareTree(tree.value, {
      query: listQuery.value,
      sort: listSort.value,
      hideEmpty: hideEmpty.value,
      // The server's count already covers the tags underneath.
      count: node => node.itemCount ?? 0,
    })
  );
  const filtered = computed(() => listQuery.value.trim() !== "" || hideEmpty.value);

  const preferences = useViewPreferences();
  const showRail = computed(
    () =>
      listSort.value === "name" &&
      showAlphabetRail(countNodes(shownTree.value), preferences.value.alphabetRailThreshold)
  );
  const list = ref<HTMLElement | null>(null);
  const { available, jumpTo } = useTreeRail(() => shownTree.value, treeState, list);

  const route = useRouter();

  onMounted(() => {
    const query = route.currentRoute.value.query;

    if (query && query[tagTreeId]) {
      const data = JSON.parse(query[tagTreeId] as string);

      for (const key in data) {
        treeState.value[key] = data[key];
      }
    }
  });

  watch(
    treeState,
    () => {
      route.replace({
        query: {
          [tagTreeId]: JSON.stringify(treeState.value),
        },
      });
    },
    { deep: true }
  );

  function closeAll() {
    for (const key in treeState.value) {
      treeState.value[key] = false;
    }
  }

  function openTagChildren(items: TagTreeItem[]) {
    for (const item of items) {
      if (item.children.length > 0) {
        treeState.value[item.id.replace(/-/g, "").substring(0, 8)] = true;
        openTagChildren(item.children);
      }
    }
  }

  function openAll() {
    if (!tree.value) return;

    openTagChildren(tree.value);
  }
</script>

<template>
  <BaseContainer :class="showRail ? 'pr-7 md:pr-4' : ''">
    <div class="mb-2 flex justify-between">
      <BaseSectionHeader as="h1">{{ $t("global.tags") }}</BaseSectionHeader>
      <div>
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

    <ListControls
      v-model:query="listQuery"
      v-model:sort="listSort"
      v-model:hide-empty="hideEmpty"
      :search-label="$t('tags.search')"
      :hide-empty-label="$t('tags.hide_empty')"
    />

    <BaseCard>
      <div ref="list" class="p-2">
        <TagTreeRoot :tags="shownTree" :tree-id="tagTreeId" :filtered="filtered" />
      </div>
    </BaseCard>
    <AlphabetJumpRail v-if="showRail" :available="available" @jump="jumpTo" />
  </BaseContainer>
</template>
