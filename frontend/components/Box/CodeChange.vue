<!-- Sets or removes the box code of the selected entries. -->
<template>
  <div v-if="loading" class="flex justify-center py-4">
    <MdiLoading class="size-6 animate-spin" :aria-label="$t('global.loading')" />
  </div>
  <p v-else-if="loadFailed" role="alert" class="text-sm text-destructive">{{ $t("box_code.bulk.load_failed") }}</p>
  <form v-else class="flex flex-col gap-4" @submit.prevent="apply({ draft })">
    <BoxCodeInput v-model="draft" :placeholder="mixed ? $t('box_code.bulk.mixed') : undefined" />
    <div class="flex flex-wrap justify-end gap-2">
      <Button
        v-if="anyCode"
        v-write-guard
        type="button"
        variant="destructive"
        :disabled="saving || busy"
        @click="remove"
      >
        {{ confirmingRemove ? $t("box_code.bulk.confirm_remove") : $t("box_code.bulk.remove") }}
      </Button>
      <Button v-write-guard type="submit" :disabled="saving || busy || !draft.code.trim()">
        <MdiLoading v-if="saving" class="animate-spin" />
        <span v-else>{{ $t("box_code.bulk.apply") }}</span>
      </Button>
    </div>
  </form>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import { Button } from "@/components/ui/button";
  import BoxCodeInput from "~/components/Box/CodeInput.vue";
  import MdiLoading from "~icons/mdi/loading";
  import type { EntitySummary } from "~~/lib/api/types/data-contracts";
  import { applyBoxCode, type BulkChange } from "~~/lib/box-code/bulk";
  import { draftFrom, normalizeBoxCode, pairError, readBoxCode, resolveDraft } from "~~/lib/box-code/fields";
  import { itemWrites } from "~~/lib/serial-queue";

  // `onSaved` is a prop because it has to run even if the dialog was dismissed meanwhile.
  const props = defineProps<{ items: EntitySummary[]; onSaved?: () => void }>();
  const emit = defineEmits<{ (e: "done", updated: number): void }>();

  const api = useUserApi();
  // Shared with the other bulk actions so their writes don't interleave.
  const { busy } = useItemBulkActions();
  const { t } = useI18n();

  const draft = ref(draftFrom({ code: "", raw: "" }));
  const loading = ref(true);
  const loadFailed = ref(false);
  const saving = ref(false);
  const mixed = ref(false);
  const anyCode = ref(false);
  const confirmingRemove = ref(false);
  const targets = props.items.map(({ id, name }) => ({ id, name }));

  onMounted(async () => {
    try {
      const codes: string[] = [];
      // One at a time, as the save is.
      for (const { id } of targets) {
        const { data, error } = await api.items.get(id);
        if (error) throw new Error("failed to load entry");
        codes.push(readBoxCode(data.fields).code);
      }
      anyCode.value = codes.some(Boolean);
      const distinct = new Set(codes.map(normalizeBoxCode));
      if (distinct.size === 1) draft.value = draftFrom({ code: codes[0]!, raw: "" });
      else mixed.value = true;
    } catch (error) {
      console.error(error);
      loadFailed.value = true;
    } finally {
      loading.value = false;
    }
  });

  function remove() {
    if (!confirmingRemove.value) confirmingRemove.value = true;
    else apply({ remove: true });
  }

  async function apply(change: BulkChange) {
    if (saving.value || busy.value) return;
    if (!change.remove) {
      const error = pairError(resolveDraft(change.draft));
      if (error) {
        toast.error(t(`box_code.error.${error}`));
        return;
      }
    }

    saving.value = true;
    busy.value = true;
    const { updated, failed, skipped } = await itemWrites.run(() => applyBoxCode(api.items, targets, change));
    busy.value = false;
    saving.value = false;

    if (updated) toast.success(t("box_code.bulk.result", { updated }));
    if (failed.length) toast.error(t("box_code.bulk.failed", { names: failed.join(", ") }));
    if (skipped.length) toast.warning(t("box_code.bulk.skipped", { names: skipped.join(", ") }));
    if (updated) props.onSaved?.();
    emit("done", updated);
  }
</script>
