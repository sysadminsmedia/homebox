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
  import { BrowserMultiFormatReader } from "@zxing/library";

  const emit = defineEmits<{ (e: "scanned", text: string): void }>();

  const { t } = useI18n();
  const video = ref<HTMLVideoElement>();
  const errorMessage = ref("");
  const reader = new BrowserMultiFormatReader();
  let stream: MediaStream | null = null;
  let stopped = false;

  function stop() {
    stopped = true;
    reader.reset();
    stream?.getTracks().forEach(track => track.stop());
    stream = null;
  }

  onMounted(async () => {
    if (!navigator?.mediaDevices?.getUserMedia) {
      errorMessage.value = t("scanner.unsupported");
      return;
    }
    try {
      const acquired = await navigator.mediaDevices.getUserMedia({ video: { facingMode: { ideal: "environment" } } });
      // Closed while the camera was starting.
      if (stopped || !video.value) {
        acquired.getTracks().forEach(track => track.stop());
        return;
      }
      stream = acquired;
      await reader.decodeFromStream(acquired, video.value, result => {
        if (!result || stopped) return;
        stop();
        emit("scanned", result.getText());
      });
      if (stopped) reader.reset();
    } catch (error) {
      if (stopped) return;
      console.error("Scanner error:", error);
      const denied = error instanceof Error && error.name === "NotAllowedError";
      errorMessage.value = t(denied ? "scanner.permission_denied" : "scanner.error");
      stop();
    }
  });

  onBeforeUnmount(stop);
</script>
