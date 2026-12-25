<!--
  A camera preview that reads one code. It is shown inline, inside whatever asked
  for it: the dialog provider shows one dialog at a time, so opening the scanner
  dialog would close the form being filled in.
-->
<template>
  <div class="flex flex-col gap-2">
    <p v-if="errorMessage" class="text-sm text-destructive" role="alert">{{ errorMessage }}</p>
    <!-- eslint-disable-next-line tailwindcss/no-custom-classname -->
    <video v-show="!errorMessage" ref="video" class="aspect-video w-full rounded-lg bg-muted" muted playsinline />
  </div>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { BrowserMultiFormatReader, type Exception, type Result } from "@zxing/library";
  import { createScanSession } from "~~/lib/camera/scan-session";

  const emit = defineEmits<{ (e: "scanned", text: string): void }>();

  const { t } = useI18n();
  const video = ref<HTMLVideoElement>();
  const errorMessage = ref("");
  const session = createScanSession<Result, Exception>(() => new BrowserMultiFormatReader());

  onMounted(async () => {
    if (!navigator?.mediaDevices?.getUserMedia) {
      errorMessage.value = t("scanner.unsupported");
      return;
    }
    try {
      await session.start({ video: { facingMode: { ideal: "environment" } } }, video.value!, result => {
        if (!result) return;
        session.stop();
        emit("scanned", result.getText());
      });
    } catch (error) {
      console.error("Scanner error:", error);
      const denied = error instanceof Error && error.name === "NotAllowedError";
      errorMessage.value = t(denied ? "scanner.permission_denied" : "scanner.error");
    }
  });

  onBeforeUnmount(session.stop);
</script>
