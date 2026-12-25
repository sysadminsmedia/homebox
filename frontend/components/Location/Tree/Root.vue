<script setup lang="ts">
  import type { TreeItem } from "~~/lib/api/types/data-contracts";
  import LocationTreeNode from "./Node.vue";
  import { Button } from "~~/components/ui/button";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";

  type Props = {
    locs: TreeItem[];
    treeId: string;
    showItems?: boolean;
    /** The list was narrowed by a search or filter. */
    filtered?: boolean;
    counts?: Map<string, number>;
  };

  const { openDialog } = useDialog();

  const props = defineProps<Props>();
</script>

<template>
  <div>
    <div
      v-if="locs.length === 0"
      class="py-6 text-center text-sm text-muted-foreground"
      role="status"
      aria-live="polite"
    >
      <p v-if="filtered" class="mx-auto max-w-xs">{{ $t("locations.no_matches") }}</p>
      <template v-else>
        <p class="mx-auto max-w-xs">
          {{ $t("components.location.tree.no_locations") }}
        </p>
        <Button
          class="mt-3"
          variant="outline"
          size="sm"
          type="button"
          :aria-label="$t('global.create')"
          @click="openDialog(DialogID.CreateEntity, { params: { baseType: 'location' } })"
        >
          {{ $t("global.create") }}
        </Button>
      </template>
    </div>

    <ul role="tree" :aria-labelledby="treeId" class="space-y-1">
      <li v-for="item in locs" :key="item.id" role="treeitem">
        <LocationTreeNode :item="item" :tree-id="treeId" :show-items="props.showItems ?? true" :counts="counts" />
      </li>
    </ul>
  </div>
</template>
