<template>
  <div class="pointer-events-none absolute inset-0 z-20 flex flex-col justify-between">
    <!-- Top bar -->
    <div class="pointer-events-auto flex items-center gap-3 bg-background/60 p-3 backdrop-blur-sm">
      <Button
        variant="ghost"
        size="icon"
        :aria-label="t('scanner_ar.back')"
        :title="t('scanner_ar.back')"
        @click="$emit('back')"
      >
        <MdiArrowLeft class="size-5" />
      </Button>
      <span class="text-sm font-semibold text-foreground">{{ t("scanner_ar.title") }}</span>
      <div class="grow" />
      <div v-if="isScanning" class="flex items-center gap-1.5">
        <span class="size-2 animate-pulse rounded-full bg-green-500" />
        <span class="text-xs text-muted-foreground">{{ t("scanner_ar.scanning") }}</span>
      </div>
    </div>

    <!-- Bottom bar -->
    <div class="pointer-events-auto flex items-center justify-center gap-4 bg-background/60 p-3 backdrop-blur-sm">
      <Button variant="outline" size="sm" @click="$emit('switchCamera')">
        <MdiCameraFlip class="mr-1.5 size-4" />
        {{ t("scanner_ar.switch_camera") }}
      </Button>
      <Button
        v-if="torchAvailable"
        :variant="torchOn ? 'default' : 'outline'"
        size="sm"
        :aria-pressed="torchOn"
        :aria-label="torchOn ? t('scanner.torch_off') : t('scanner.torch_on')"
        :title="torchOn ? t('scanner.torch_off') : t('scanner.torch_on')"
        @click="$emit('toggleTorch')"
      >
        <MdiFlashlight v-if="torchOn" class="size-4" />
        <MdiFlashlightOff v-else class="size-4" />
      </Button>
      <Button variant="outline" size="sm" @click="navigateTo('/box-finder')">
        <MdiCrosshairsGps class="mr-1.5 size-4" />
        {{ t("box_finder.title") }}
      </Button>
    </div>
  </div>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "@/components/ui/button";
  import MdiArrowLeft from "~icons/mdi/arrow-left";
  import MdiCameraFlip from "~icons/mdi/camera-flip";
  import MdiCrosshairsGps from "~icons/mdi/crosshairs-gps";
  import MdiFlashlight from "~icons/mdi/flashlight";
  import MdiFlashlightOff from "~icons/mdi/flashlight-off";

  defineProps<{
    isScanning: boolean;
    torchAvailable: boolean;
    torchOn: boolean;
  }>();

  defineEmits<{
    back: [];
    switchCamera: [];
    toggleTorch: [];
  }>();

  const { t } = useI18n();
</script>
