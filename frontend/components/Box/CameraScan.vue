<!--
  A camera preview that reads one code. It is shown inline, inside whatever asked
  for it: the dialog provider shows one dialog at a time, so opening the scanner
  dialog would close the form being filled in.
-->
<template>
  <div class="flex flex-col gap-2">
    <p v-if="errorMessage" class="text-sm text-destructive" role="alert">{{ errorMessage }}</p>
    <!-- eslint-disable tailwindcss/no-custom-classname -->
    <video
      v-show="!errorMessage"
      ref="video"
      class="aspect-video w-full rounded-lg bg-muted"
      autoplay
      muted
      playsinline
    />
    <!-- eslint-enable tailwindcss/no-custom-classname -->
  </div>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { createScanSession } from "~~/lib/camera/scan-session";
  import { needsConfirmation } from "~~/lib/scan/classify";

  const emit = defineEmits<{ (e: "scanned", text: string): void }>();

  const { t } = useI18n();
  const video = ref<HTMLVideoElement>();
  const errorMessage = ref("");
  const session = createScanSession();
  // Formats without a mandatory check digit (e.g. ITF) must match across two frames.
  let pending: { rawValue: string; format: string } | null = null;

  onMounted(async () => {
    if (!navigator?.mediaDevices?.getUserMedia) {
      errorMessage.value = t("scanner.unsupported");
      return;
    }
    try {
      await session.start(
        { video: { facingMode: { ideal: "environment" } } },
        video.value!,
        barcodes => {
          const checked = barcodes.find(b => !needsConfirmation(b.format));
          if (checked) {
            pending = null;
            session.stop();
            emit("scanned", checked.rawValue);
            return;
          }
          const candidate = barcodes[0];
          if (!candidate) return;
          if (pending && pending.rawValue === candidate.rawValue && pending.format === candidate.format) {
            pending = null;
            session.stop();
            emit("scanned", candidate.rawValue);
          } else {
            pending = { rawValue: candidate.rawValue, format: candidate.format };
          }
        },
        error => {
          console.error("Scanner error:", error);
          errorMessage.value = t("scanner.error");
        }
      );
    } catch (error) {
      console.error("Scanner error:", error);
      const denied = error instanceof Error && error.name === "NotAllowedError";
      errorMessage.value = t(denied ? "scanner.permission_denied" : "scanner.error");
    }
  });

  onBeforeUnmount(() => {
    pending = null;
    session.stop();
  });
</script>
