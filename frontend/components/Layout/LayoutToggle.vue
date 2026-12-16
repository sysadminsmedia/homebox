<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "@/components/ui/button";
  import { toast } from "@/components/ui/sonner";
  import MdiMapPlus from "~icons/mdi/map-plus";
  import MdiMapMinus from "~icons/mdi/map-minus";

  // Makes a location a layout, or takes the layout off it; the location and what is inside it stay.
  const props = defineProps<{ locationId: string }>();
  const { t } = useI18n();
  const api = useUserApi();
  const confirm = useConfirm();

  const refreshKey = ref(0);
  const isLayout = computedAsync(async () => {
    void refreshKey.value;
    const { data } = await api.layouts.getAll();
    return (data ?? []).some(l => l.id === props.locationId);
  }, null);

  async function make() {
    const { error } = await api.layouts.create({ locationId: props.locationId, width: 900, height: 560 });
    if (error) {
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
    const { error } = await api.layouts.delete(props.locationId);
    if (error) {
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
