<template>
  <Dialog :dialog-id="DialogID.Scanner">
    <!-- On phones the dialog fills the screen so the viewfinder can be large. -->
    <DialogScrollContent
      class="max-sm:my-0 max-sm:min-h-dvh max-sm:max-w-full max-sm:content-start max-sm:p-4 max-sm:pb-[calc(1rem+env(safe-area-inset-bottom,0px))] max-sm:pt-[calc(1rem+env(safe-area-inset-top,0px))] max-sm:[&>button.absolute]:top-[calc(0.75rem+env(safe-area-inset-top,0px))]"
    >
      <DialogHeader>
        <DialogTitle>{{ t("scanner.title") }}</DialogTitle>
      </DialogHeader>
      <div>
        <!-- Foreground text reads well on the light red box in every theme except
             "coffee", whose foreground is too dark there; it keeps the red text. -->
        <div
          v-if="errorMessage"
          class="mb-5 flex items-center gap-2 rounded-md border border-destructive bg-destructive/10 p-4 text-foreground [.theme-coffee_&]:text-destructive"
          role="alert"
        >
          <MdiAlertCircleOutline class="shrink-0 text-destructive" aria-hidden="true" />
          <span class="text-sm font-medium">{{ errorMessage }}</span>
        </div>
        <div
          v-if="detectedBarcode"
          class="mb-5 flex flex-col items-center gap-2 rounded-md border border-accent-foreground bg-accent p-4 text-accent-foreground"
          role="alert"
        >
          <div class="flex">
            <MdiBarcode class="mr-2" />
            <span class="flex-1 text-center text-sm font-medium">
              {{ detectedBarcodeType }}
              {{ $t("scanner.barcode_detected_message") }}:
              <strong>{{ detectedBarcode }}</strong>
            </span>
          </div>

          <div class="flex flex-wrap justify-center gap-2">
            <Button v-if="!draft" :disabled="loading" @click="findInInventory">
              {{ $t("scanner.barcode_find_owned") }}
            </Button>
            <Button :disabled="loading" :variant="draft ? 'default' : 'outline'" @click="handleButtonClick">
              {{ $t("scanner.barcode_fetch_data") }}
            </Button>
          </div>
        </div>
        <div class="relative">
          <!-- eslint-disable tailwindcss/no-custom-classname -->
          <video
            ref="video"
            class="aspect-video max-sm:aspect-auto w-full rounded-lg bg-muted shadow max-sm:h-[65dvh] max-sm:object-cover"
            autoplay
            muted
            playsinline
            poster="data:image/gif,AAAA"
          />
          <!-- eslint-enable tailwindcss/no-custom-classname -->
          <Button
            v-if="torchAvailable"
            :variant="torchOn ? 'default' : 'secondary'"
            size="icon"
            class="absolute bottom-3 right-3 size-12 rounded-full"
            :aria-pressed="torchOn"
            :aria-label="torchOn ? t('scanner.torch_off') : t('scanner.torch_on')"
            :title="torchOn ? t('scanner.torch_off') : t('scanner.torch_on')"
            @click="toggleTorch"
          >
            <MdiFlashlight v-if="torchOn" class="size-6" />
            <MdiFlashlightOff v-else class="size-6" />
          </Button>
        </div>
        <div class="mt-4 flex items-stretch gap-2">
          <Select v-model="selectedSource">
            <SelectTrigger class="min-w-0 flex-1" :aria-label="t('scanner.select_video_source')">
              <SelectValue :placeholder="t('scanner.select_video_source')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="source in sources" :key="source.deviceId" :value="source.deviceId">
                {{ source.label }}
              </SelectItem>
            </SelectContent>
          </Select>
          <Button variant="outline" class="h-auto shrink-0" @click="openArMode">
            <MdiCameraOutline class="mr-2" />
            {{ t("scanner_ar.ar_mode") }}
          </Button>
        </div>
        <Button variant="outline" class="mt-3 w-full" @click="openBoxLabels">
          <MdiQrcodeEdit class="mr-2" />
          {{ t("box_code.labels.title") }}
        </Button>
        <Button variant="outline" class="mt-3 w-full" @click="openBoxFinder">
          <MdiCrosshairsGps class="mr-2" />
          {{ t("box_finder.title") }}
        </Button>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>

<script setup lang="ts">
  import { computed, ref, watch } from "vue";
  import { useI18n } from "vue-i18n";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from "@/components/ui/dialog";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { Button } from "@/components/ui/button";
  import MdiBarcode from "~icons/mdi/barcode";
  import MdiAlertCircleOutline from "~icons/mdi/alert-circle-outline";
  import MdiCameraOutline from "~icons/mdi/camera-outline";
  import MdiCrosshairsGps from "~icons/mdi/crosshairs-gps";
  import MdiFlashlight from "~icons/mdi/flashlight";
  import MdiFlashlightOff from "~icons/mdi/flashlight-off";
  import MdiQrcodeEdit from "~icons/mdi/qrcode-edit";
  import { toast } from "@/components/ui/sonner";
  import { findBoxEntities } from "~~/lib/box-code/match";
  import { afterLookup, createScanGuard, resolveScan } from "~~/lib/box-code/scan";
  import { useDocumentVisibility } from "@vueuse/core";
  import { isProductFormat } from "@/lib/scan/classify";
  import { setTorch, torchSupported, videoTrack } from "@/lib/camera/torch";
  import { createScanSession } from "@/lib/camera/scan-session";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { parseProductBarcode, type ProductBarcode } from "@/lib/product-barcode";

  const { t } = useI18n();
  const { activeDialog, openDialog, closeDialog, registerOpenDialogCallback } = useDialog();
  const open = computed(() => activeDialog && activeDialog.value === DialogID.Scanner);

  const sources = ref<MediaDeviceInfo[]>([]);
  const selectedSource = ref<string | null>(null);
  const loading = ref(false);
  const video = ref<HTMLVideoElement>();
  const scan = createScanSession();
  const errorMessage = ref<string | null>(null);
  const detectedBarcode = ref<string>("");
  const detectedBarcodeType = ref<string>("");
  let detected: ProductBarcode | null = null;
  // Who opened the scanner; reset by every open.
  const purpose = ref<"inventory" | "select">();
  const draft = ref(false);
  let onSelect: ((barcode: ProductBarcode) => void) | undefined;
  const torchAvailable = ref(false);
  const torchOn = ref(false);
  const api = useUserApi();
  const { rules, mode } = useBoxSettings();
  const guard = createScanGuard();

  const resetTorch = () => {
    torchAvailable.value = false;
    torchOn.value = false;
  };

  const applyTorch = async (on: boolean) => {
    const track = videoTrack(video.value);
    if (!track) return resetTorch();
    try {
      await setTorch(track, on);
      // The camera may have been switched or closed in the meantime.
      if (videoTrack(video.value) === track) torchOn.value = on;
    } catch (err) {
      console.warn("failed to set the torch", err);
      if (videoTrack(video.value) === track) resetTorch();
    }
  };

  const toggleTorch = () => applyTorch(!torchOn.value);

  // A hidden page can lose the torch, so come back with it off.
  const visibility = useDocumentVisibility();
  watch(visibility, state => {
    if (state === "visible" && torchOn.value) void applyTorch(false);
  });

  const LAST_USED_DEVICE_ID_KEY = "homebox:lastUsedDeviceId";

  const handleError = (error: unknown) => {
    console.error("Scanner error:", error);
    errorMessage.value = t("scanner.error");
  };

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.Scanner, params => {
      purpose.value = params?.purpose;
      draft.value = !!params?.draft;
      onSelect = params?.onSelect;
    });
    onUnmounted(cleanup);
  });

  const handleButtonClick = () => {
    if (!detected) return;
    openDialog(DialogID.ProductImport, {
      params: { barcode: detected, draft: draft.value },
    });
  };

  const findInInventory = () => {
    if (!detected) return;
    openDialog(DialogID.ProductFind, { params: { barcode: detected } });
  };

  const handleProduct = (barcode: ProductBarcode) => {
    detected = barcode;
    if (purpose.value === "inventory") return findInInventory();
    if (purpose.value === "select") return onSelect?.(barcode);
    console.info("Barcode detected");
    detectedBarcode.value = barcode.raw;
    detectedBarcodeType.value = barcode.symbology;
  };

  const openBoxLabels = () => {
    closeDialog(DialogID.Scanner);
    navigateTo("/box/labels");
  };

  function leaveFor(to: Parameters<typeof navigateTo>[0]) {
    closeDialog(DialogID.Scanner);
    navigateTo(to);
  }

  /** Forgets the lookup in progress: its camera is gone or was swapped. */
  function dropLookup() {
    guard.reset();
    loading.value = false;
  }

  async function handleScan(raw: string, format: string) {
    const current = guard.ticket();
    const isProduct = isProductFormat(format);
    // Someone picking a product barcode, or with a form half filled, stays put:
    // no box lookup and no navigating away, whatever the camera sees.
    if (purpose.value || draft.value) {
      if (isProduct) {
        showProduct(raw, format);
      } else {
        errorMessage.value = t("components.item.product_import.error_invalid_barcode");
        guard.markMissed(raw);
        loading.value = false;
      }
      return;
    }
    const target = resolveScan(raw, format, rules.value, { origin: window.location.origin, base: useAppBase() });
    if (target.kind === "navigate") {
      leaveFor(target.path);
      return;
    }

    let found = 0;
    let failed = false;
    try {
      const result = await findBoxEntities(api.items, { raw, codes: target.codes, format }, mode.value);
      found = result.entries.length;
    } catch (error) {
      console.error(error);
      failed = true;
    }
    // The scanner was closed or the camera changed while the server was asked.
    if (!current()) return;

    const next = afterLookup(target, { found, isProduct });
    if (next === "box") {
      leaveFor({ path: "/box", query: { scan: raw, format } });
      return;
    }
    if (next === "path") {
      if (failed) toast.error(t("box_code.scan.lookup_failed"));
      leaveFor(target.path!);
      return;
    }

    errorMessage.value = failed ? t("box_code.scan.lookup_failed") : isProduct ? null : t("box_code.scan.no_match");
    // The camera keeps seeing this label. Only a real answer would stay the same.
    if (failed) guard.markFailed(raw);
    else guard.markMissed(raw);
    loading.value = false;
    // A barcode for a new element
    if (isProduct) showProduct(raw, format, false);
  }

  /** Offers, or hands on, a scanned product barcode once its check digit holds. */
  function showProduct(raw: string, format: string, settle = true) {
    if (settle) {
      errorMessage.value = null;
      guard.markMissed(raw);
      loading.value = false;
    }
    const barcode = parseProductBarcode(raw, format);
    if (barcode) handleProduct(barcode);
    else errorMessage.value = t("components.item.product_import.error_invalid_barcode");
  }

  const openArMode = () => {
    closeDialog(DialogID.Scanner);
    navigateTo("/scanner-ar");
  };

  const openBoxFinder = () => {
    closeDialog(DialogID.Scanner);
    navigateTo("/box-finder");
  };

  const startScanner = async () => {
    errorMessage.value = null;
    if (!(navigator && navigator.mediaDevices && "enumerateDevices" in navigator.mediaDevices)) {
      errorMessage.value = t("scanner.unsupported");
      return;
    }

    try {
      // Request camera permission first
      try {
        const stream = await navigator.mediaDevices.getUserMedia({ video: true });
        stream.getTracks().forEach(track => track.stop());
      } catch (err: unknown) {
        if (err instanceof Error && err.name === "NotAllowedError") {
          errorMessage.value = t("scanner.permission_denied");
          return;
        }
        throw err;
      }

      const devices = (await navigator.mediaDevices.enumerateDevices()).filter(d => d.kind === "videoinput");
      // Closed meanwhile: choosing a camera now would keep the next open from starting it.
      if (!open.value) return;
      sources.value = devices;

      if (devices.length > 0) {
        let lastUsedDeviceId: string | null = null;
        try {
          lastUsedDeviceId = localStorage.getItem(LAST_USED_DEVICE_ID_KEY);
        } catch (e) {
          console.debug("failed to read selected camera", e);
        }

        selectedSource.value = devices[0]!.deviceId;
        for (const device of devices) {
          if (device.deviceId === lastUsedDeviceId) {
            selectedSource.value = device.deviceId;
            break;
          } else if (device.label.toLowerCase().includes("back")) {
            selectedSource.value = device.deviceId;
          }
        }
      } else {
        errorMessage.value = t("scanner.no_sources");
      }
    } catch (err) {
      handleError(err);
    }
  };

  const stopScanner = () => {
    dropLookup();
    scan.stop();
    resetTorch();
    sources.value = [];
    selectedSource.value = null;
  };

  watch(open, async isOpen => {
    if (isOpen) {
      detectedBarcode.value = "";
      await startScanner();
    } else {
      stopScanner();
    }
  });

  watch(selectedSource, async newSource => {
    if (!open.value || !newSource) return;
    dropLookup();
    scan.stop();
    resetTorch();

    try {
      localStorage.setItem(LAST_USED_DEVICE_ID_KEY, newSource);
    } catch (e) {
      console.warn("failed to persist selected camera", e);
    }

    try {
      const constraints = { video: { deviceId: { exact: newSource } } };
      const started = await scan.start(
        constraints,
        video.value!,
        barcodes => {
          guard.observe(barcodes.map(b => b.rawValue));
          if (loading.value || !open.value) return;
          // When picking a product barcode, prefer retail formats so an
          // adjacent non-product label does not flash "Invalid barcode".
          const ordered =
            purpose.value || draft.value
              ? [...barcodes].sort((a, b) => Number(isProductFormat(b.format)) - Number(isProductFormat(a.format)))
              : barcodes;
          const next = ordered.find(b => guard.shouldProcess(b.rawValue));
          if (!next) return;
          loading.value = true;
          handleScan(next.rawValue, next.format).catch(error => {
            handleError(error);
            loading.value = false;
          });
        },
        err => {
          resetTorch();
          handleError(err);
        }
      );
      // The stream is attached and playing now, unless the camera changed meanwhile.
      if (started) torchAvailable.value = torchSupported(videoTrack(video.value));
    } catch (err) {
      handleError(err);
    }
  });

  onUnmounted(() => {
    stopScanner();
  });
</script>
