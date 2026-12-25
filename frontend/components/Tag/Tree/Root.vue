<script setup lang="ts">
  import { Button } from "~~/components/ui/button";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import type { TagTreeItem } from "./types";
  import TagTreeNode from "./Node.vue";

  type Props = {
    tags: TagTreeItem[];
    treeId: string;
    /** The list was narrowed by a search or filter. */
    filtered?: boolean;
  };

  const { openDialog } = useDialog();

  defineProps<Props>();
</script>

<template>
  <div>
    <div
      v-if="tags.length === 0"
      class="py-6 text-center text-sm text-muted-foreground"
      role="status"
      aria-live="polite"
    >
      <p v-if="filtered" class="mx-auto max-w-xs">{{ $t("tags.no_matches") }}</p>
      <template v-else>
        <p class="mx-auto max-w-xs">
          {{ $t("tags.no_results") }}
        </p>
        <Button
          class="mt-3"
          variant="outline"
          size="sm"
          type="button"
          :aria-label="$t('components.tag.create_modal.title') || $t('global.create')"
          @click="openDialog(DialogID.CreateTag)"
        >
          {{ $t("components.tag.create_modal.title") || $t("global.create") }}
        </Button>
      </template>
    </div>

    <ul role="tree" :aria-labelledby="treeId" class="space-y-1">
      <li v-for="item in tags" :key="item.id" role="treeitem">
        <TagTreeNode :item="item" :tree-id="treeId" />
      </li>
    </ul>
  </div>
</template>
