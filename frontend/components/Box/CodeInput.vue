<template>
  <div class="flex w-full flex-col gap-1.5">
    <Label :for="id" class="px-1">{{ $t("box_code.label") }}</Label>
    <div class="flex gap-2">
      <Input
        :id="id"
        :model-value="draft.code"
        :placeholder="placeholder"
        maxlength="500"
        autocomplete="off"
        class="w-full"
        @update:model-value="value => (draft = { ...draft, code: String(value) })"
      />
      <Button
        type="button"
        variant="outline"
        size="icon"
        class="shrink-0"
        :aria-label="$t('box_code.scan_button')"
        :aria-pressed="scanning"
        @click="scanning = !scanning"
      >
        <MdiClose v-if="scanning" class="size-5" aria-hidden="true" />
        <MdiQrcodeScan v-else class="size-5" aria-hidden="true" />
      </Button>
    </div>
    <BoxCameraScan v-if="scanning" @scanned="onScanned" />
    <p v-if="raw" class="break-all px-1 text-xs text-muted-foreground">
      {{ $t("box_code.linked_label", { raw }) }}
    </p>
  </div>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { Label } from "@/components/ui/label";
  import BoxCameraScan from "~/components/Box/CameraScan.vue";
  import MdiClose from "~icons/mdi/close";
  import MdiQrcodeScan from "~icons/mdi/qrcode-scan";
  import { resolveDraft, type BoxDraft } from "~~/lib/box-code/fields";
  import { scannedDraft } from "~~/lib/box-code/scan";

  const draft = defineModel<BoxDraft>({ required: true });
  defineProps<{ placeholder?: string }>();

  const { t } = useI18n();
  const id = useId();
  const { rules } = useBoxSettings();
  const scanning = ref(false);
  const raw = computed(() => resolveDraft(draft.value).raw);

  function onScanned(text: string) {
    scanning.value = false;
    const result = scannedDraft(text, rules.value);
    draft.value = result.draft;
    if (result.unknownUrl) toast.info(t("box_code.unknown_label"));
  }
</script>
