<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "@/components/ui/button";
  import { toast } from "@/components/ui/sonner";
  import MdiMapPlus from "~icons/mdi/map-plus";
  import MdiMapMinus from "~icons/mdi/map-minus";
  import type { EntityFieldData, EntityUpdate } from "~~/lib/api/types/data-contracts";
  import { withSizeFields, withoutSizeFields } from "~~/lib/map/mapEdit";
  import { mapSizeOf } from "~~/lib/map/mapFields";

  // Makes a top-level location a layout by giving it a map size, or takes the size off again. The location and what
  // is inside it stay; the racks keep their own map fields, so making it a layout again brings them back.
  const props = defineProps<{ locationId: string }>();
  const { t } = useI18n();
  const api = useUserApi();
  const confirm = useConfirm();

  const refreshKey = ref(0);
  const isLayout = computedAsync(async () => {
    void refreshKey.value;
    const { data } = await api.items.getLocation(props.locationId);
    return data ? mapSizeOf(data) !== null : null;
  }, null);

  async function writeFields(change: (fields: EntityFieldData[]) => EntityFieldData[]): Promise<boolean> {
    const { data: e, error: loadError } = await api.items.getLocation(props.locationId);
    if (loadError || !e) {
      return false;
    }
    const payload: EntityUpdate = {
      ...e,
      parentId: e.parent?.id ?? null,
      tagIds: e.tags?.map(tag => tag.id) ?? [],
      purchasePrice: e.purchasePrice || 0,
      soldPrice: e.soldPrice || 0,
      entityTypeId: e.entityType?.id,
      fields: change(e.fields ?? []),
    };
    const { error } = await api.items.updateLocation(props.locationId, payload);
    return !error;
  }

  async function make() {
    if (!(await writeFields(f => withSizeFields(f, { width: 900, height: 560 })))) {
      toast.error(t("layout.toast.make_failed"));
      return;
    }
    toast.success(t("layout.toast.made"));
    await navigateTo(`/layout?layout=${props.locationId}`);
  }

  async function remove() {
    const { isCanceled } = await confirm.open(t("layout.remove_confirm"));
    if (isCanceled) {
      return;
    }
    if (!(await writeFields(withoutSizeFields))) {
      toast.error(t("layout.toast.remove_failed"));
      return;
    }
    toast.success(t("layout.toast.removed"));
    refreshKey.value++;
  }
</script>

<template>
  <template v-if="isLayout !== null">
    <Button v-if="isLayout" variant="outline" class="w-9 md:w-auto" data-layout-remove @click="remove">
      <MdiMapMinus />
      <span class="hidden md:inline">{{ $t("layout.remove") }}</span>
    </Button>
    <Button v-else variant="outline" class="w-9 md:w-auto" data-layout-make @click="make">
      <MdiMapPlus />
      <span class="hidden md:inline">{{ $t("layout.make") }}</span>
    </Button>
  </template>
</template>
