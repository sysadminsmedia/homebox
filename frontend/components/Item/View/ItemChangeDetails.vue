<script setup lang="ts">
  import { Dialog, DialogContent, DialogFooter, DialogTitle, DialogHeader } from "@/components/ui/dialog";
  import { Button } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import type { EntityPatch, EntitySummary, TagOut } from "~/lib/api/types/data-contracts";
  import LocationSelector from "~/components/Location/Selector.vue";
  import MdiLoading from "~icons/mdi/loading";
  import { toast } from "~/components/ui/sonner";
  import { useI18n } from "vue-i18n";
  import TagSelector from "~/components/Tag/Selector.vue";
  import { runSequentially } from "~/lib/item-selection";
  import { itemWrites } from "~/lib/serial-queue";

  const { closeDialog, registerOpenDialogCallback } = useDialog();

  const api = useUserApi();
  const { t } = useI18n();
  const tagStore = useTagStore();

  const allTags = computed(() => tagStore.tags);

  const items = ref<EntitySummary[]>([]);
  // Shared with the other bulk actions so their writes don't interleave.
  const { busy } = useItemBulkActions();
  const saving = ref(false);
  let onDone: (() => void) | undefined;

  const enabled = reactive({
    changeLocation: false,
    addTags: false,
    removeTags: false,
  });

  const newLocation = ref<EntitySummary | null>(null);
  const addTags = ref<string[]>([]);
  const removeTags = ref<string[]>([]);

  const availableToAddTags = ref<TagOut[]>([]);
  const availableToRemoveTags = ref<TagOut[]>([]);

  const intersectTagIds = (items: EntitySummary[]): string[] => {
    if (items.length === 0) return [];
    const counts = new Map<string, number>();
    for (const it of items) {
      const seen = new Set<string>();
      for (const l of it.tags || []) seen.add(l.id);
      for (const id of seen) counts.set(id, (counts.get(id) || 0) + 1);
    }
    return [...counts.entries()].filter(([_, c]) => c === items.length).map(([id]) => id);
  };

  const unionTagIds = (items: EntitySummary[]): string[] => {
    const s = new Set<string>();
    for (const it of items) for (const l of it.tags || []) s.add(l.id);
    return Array.from(s);
  };

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.ItemChangeDetails, params => {
      items.value = params.items;
      onDone = params.onDone;
      newLocation.value = null;
      addTags.value = [];
      removeTags.value = [];
      enabled.changeLocation = params.changeLocation ?? false;
      enabled.addTags = params.addTags ?? false;
      enabled.removeTags = params.removeTags ?? false;

      // No preselected location: EntitySummary carries only the direct parent,
      // which may itself be an item, not the resolved location.

      if (params.addTags && params.items.length > 0) {
        const intersection = intersectTagIds(params.items);
        availableToAddTags.value = allTags.value.filter(l => !intersection.includes(l.id));
      }

      if (params.removeTags && params.items.length > 0) {
        const union = unionTagIds(params.items);
        availableToRemoveTags.value = allTags.value.filter(l => union.includes(l.id));
      }
    });

    onUnmounted(cleanup);
  });

  const save = async () => {
    const location = newLocation.value;
    const tagsToAdd = addTags.value;
    const tagsToRemove = removeTags.value;
    if (busy.value || !items.value.length || (enabled.changeLocation && !location)) {
      return;
    }

    saving.value = true;
    busy.value = true;

    // The dialog can be dismissed and these reset while the loop runs, so read them up front.
    const moving = enabled.changeLocation;
    const adding = enabled.addTags;
    const removing = enabled.removeTags;
    const done = onDone;

    const targets = items.value;
    const patchItem = async (item: EntitySummary) => {
      const patch: EntityPatch = {
        id: item.id,
      };

      if (moving) {
        patch.parentId = location!.id;
      }

      let currentTags = item.tags.map(l => l.id);

      if (adding) {
        currentTags = currentTags.concat(tagsToAdd);
      }

      if (removing) {
        currentTags = currentTags.filter(l => !tagsToRemove.includes(l));
      }

      if (adding || removing) {
        patch.tagIds = Array.from(new Set(currentTags));
      }

      const resp = await api.items.patch(item.id, patch);
      // Another change to the same selection builds on these tags, maybe before the list has reloaded.
      if (!resp.error) {
        item.tags = resp.data.tags;
      }
      return resp;
    };
    const result = await itemWrites.run(() => runSequentially(targets, patchItem));

    busy.value = false;
    if (result.failed > 0) {
      toast.error(
        t("components.item.view.table.dropdown.bulk_failed", {
          failed: result.failed,
          total: result.succeeded + result.failed,
        })
      );
    } else {
      toast.success(
        t(`components.item.view.table.dropdown.${moving ? "change_location_success" : "change_tags_success"}`)
      );
    }
    done?.();

    closeDialog(DialogID.ItemChangeDetails, true);
    enabled.changeLocation = false;
    enabled.addTags = false;
    enabled.removeTags = false;
    items.value = [];
    addTags.value = [];
    removeTags.value = [];
    availableToAddTags.value = [];
    availableToRemoveTags.value = [];
    saving.value = false;
  };
</script>

<template>
  <Dialog :dialog-id="DialogID.ItemChangeDetails">
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{{ $t("components.item.view.change_details.title") }}</DialogTitle>
      </DialogHeader>
      <LocationSelector v-if="enabled.changeLocation" v-model="newLocation" />
      <TagSelector
        v-if="enabled.addTags"
        v-model="addTags"
        :tags="availableToAddTags"
        :name="$t('components.item.view.change_details.add_tags')"
      />
      <TagSelector
        v-if="enabled.removeTags"
        v-model="removeTags"
        :tags="availableToRemoveTags"
        :name="$t('components.item.view.change_details.remove_tags')"
      />
      <DialogFooter>
        <Button type="submit" :disabled="saving || busy || (enabled.changeLocation && !newLocation)" @click="save">
          <span v-if="!saving">{{ $t("global.save") }}</span>
          <MdiLoading v-else class="animate-spin" />
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
