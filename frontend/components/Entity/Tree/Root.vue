<script setup lang="ts">
  import type { TreeNode } from "./filter";
  import EntityTreeNode from "./Node.vue";

  const props = defineProps<{
    nodes: TreeNode[];
    treeId: string;
  }>();

  const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

  const sortedNodes = computed(() => [...props.nodes].sort((a, b) => collator.compare(a.name, b.name)));
</script>

<template>
  <ul role="tree" :aria-label="$t('menu.tree')" class="space-y-1">
    <li v-for="item in sortedNodes" :key="item.id" role="treeitem">
      <EntityTreeNode :item="item" :tree-id="treeId" />
    </li>
  </ul>
</template>
