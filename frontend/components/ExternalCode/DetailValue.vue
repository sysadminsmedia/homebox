<template>
  <span class="flex w-full items-center gap-2 break-words">
    <span v-if="code" class="overflow-hidden break-all font-mono">{{ code }}</span>
    <span v-else class="text-muted-foreground">{{ $t("external_code.detail.none") }}</span>
    <span class="ml-auto flex shrink-0 items-center gap-1 sm:ml-4">
      <span
        v-if="code"
        class="opacity-0 transition-opacity duration-75 focus-within:opacity-100 group-hover:opacity-100"
      >
        <CopyText :text="code" :icon-size="16" />
      </span>
      <Button
        variant="outline"
        size="icon"
        :aria-label="code ? $t('external_code.detail.replace') : $t('external_code.detail.assign')"
        :title="code ? $t('external_code.detail.replace') : $t('external_code.detail.assign')"
        @click="scan"
      >
        <MdiQrcodeScan class="size-4" aria-hidden="true" />
      </Button>
    </span>
  </span>
</template>

<script setup lang="ts">
  import { Button } from "~/components/ui/button";
  import CopyText from "~/components/global/CopyText.vue";
  import MdiQrcodeScan from "~icons/mdi/qrcode-scan";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";

  const props = defineProps<{
    code: string | null | undefined;
    entityId: string;
    entityName: string;
  }>();

  const emit = defineEmits<{
    (e: "updated", code: string): void;
  }>();

  const { openDialog } = useDialog();

  function scan() {
    openDialog(DialogID.Scanner, {
      params: { assignTo: { id: props.entityId, name: props.entityName } },
      onClose: result => {
        if (result?.externalCode) {
          emit("updated", result.externalCode);
        }
      },
    });
  }
</script>
