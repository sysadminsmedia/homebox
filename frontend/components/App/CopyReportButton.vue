<script setup lang="ts">
  // Used by the crash screens, which render outside DialogProvider and may have no
  // Toaster: feedback stays inline, and no dialog or toast is used.
  import { Button } from "@/components/ui/button";
  import MdiContentCopy from "~icons/mdi/content-copy";

  const props = defineProps<{
    label: string;
    text: () => string;
  }>();

  const copied = ref(false);
  const manual = ref(false);
  // Computed, not a snapshot: clearing the log or running again must change what is shown.
  const manualText = computed(() => (manual.value ? props.text() : ""));
  const field = ref<HTMLTextAreaElement | null>(null);

  async function copy() {
    try {
      await navigator.clipboard.writeText(props.text());
      manual.value = false;
      copied.value = true;
      setTimeout(() => (copied.value = false), 2000);
    } catch {
      // No clipboard over plain HTTP, as on many home networks: offer the text instead.
      manual.value = true;
      await nextTick();
      field.value?.focus();
      field.value?.select();
    }
  }
</script>

<template>
  <div class="contents">
    <Button type="button" variant="outline" @click="copy">
      <MdiContentCopy class="mr-2" aria-hidden="true" />
      <span aria-live="polite">{{ copied ? $t("diagnostics.copied") : label }}</span>
    </Button>
    <label v-if="manual" class="block w-full basis-full text-left text-sm font-normal">
      {{ $t("diagnostics.copy_manually") }}
      <textarea
        ref="field"
        readonly
        rows="8"
        :value="manualText"
        class="mt-1 w-full rounded-md border bg-muted p-2 font-mono text-xs"
      />
    </label>
  </div>
</template>
