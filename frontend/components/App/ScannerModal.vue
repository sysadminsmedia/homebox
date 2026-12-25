<template>
  <Dialog :dialog-id="DialogID.Scanner">
    <DialogScrollContent>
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
              {{ detectedBarcodeType }} {{ $t("scanner.barcode_detected_message") }}:
              <strong>{{ detectedBarcode }}</strong>
            </span>
          </div>

          <ButtonGroup>
            <Button :disabled="loading" type="submit" @click="handleButtonClick">
              {{ $t("scanner.barcode_fetch_data") }}
            </Button>
          </ButtonGroup>
        </div>
        <!-- eslint-disable-next-line tailwindcss/no-custom-classname -->
        <video ref="video" class="aspect-video w-full rounded-lg bg-muted shadow" poster="data:image/gif,AAAA" />
        <div class="mt-4 flex flex-col gap-3">
          <Select v-model="selectedSource">
            <SelectTrigger class="w-full" :aria-label="t('scanner.select_video_source')">
              <SelectValue :placeholder="t('scanner.select_video_source')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="source in sources" :key="source.deviceId" :value="source.deviceId">
                {{ source.label }}
              </SelectItem>
            </SelectContent>
          </Select>
          <Button variant="outline" class="w-full" @click="openBoxLabels">
            <MdiQrcodeEdit class="mr-2" />
            {{ t("box_code.labels.title") }}
          </Button>
          <Button variant="outline" class="w-full" @click="openArMode">
            <MdiCameraOutline class="mr-2" />
            {{ t("scanner_ar.ar_mode") }}
          </Button>
        </div>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>

<script setup lang="ts">
  import { computed, ref, watch } from "vue";
  import { BarcodeFormat, BrowserMultiFormatReader, NotFoundException } from "@zxing/library";
  import { useI18n } from "vue-i18n";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from "@/components/ui/dialog";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { Button, ButtonGroup } from "@/components/ui/button";
  import MdiBarcode from "~icons/mdi/barcode";
  import MdiAlertCircleOutline from "~icons/mdi/alert-circle-outline";
  import MdiCameraOutline from "~icons/mdi/camera-outline";
  import MdiQrcodeEdit from "~icons/mdi/qrcode-edit";
  import { toast } from "@/components/ui/sonner";
  import { findBoxEntities } from "~~/lib/box-code/match";
  import { createScanGuard, resolveScan } from "~~/lib/box-code/scan";
  import { useDialog } from "@/components/ui/dialog-provider";

  const { t } = useI18n();
  const { activeDialog, openDialog, closeDialog } = useDialog();
  const open = computed(() => activeDialog && activeDialog.value === DialogID.Scanner);

  const sources = ref<MediaDeviceInfo[]>([]);
  const selectedSource = ref<string | null>(null);
  const loading = ref(false);
  const video = ref<HTMLVideoElement>();
  const codeReader = new BrowserMultiFormatReader();
  const errorMessage = ref<string | null>(null);
  const detectedBarcode = ref<string>("");
  const detectedBarcodeType = ref<string>("");
  const api = useUserApi();
  const { rules, mode } = useBoxSettings();
  const guard = createScanGuard();

  const PRODUCT_FORMATS = [
    BarcodeFormat.EAN_13,
    BarcodeFormat.UPC_A,
    BarcodeFormat.UPC_E,
    BarcodeFormat.UPC_EAN_EXTENSION,
  ];

  const LAST_USED_DEVICE_ID_KEY = "homebox:lastUsedDeviceId";

  const handleError = (error: unknown) => {
    console.error("Scanner error:", error);
    errorMessage.value = t("scanner.error");
  };

  const handleButtonClick = () => {
    openDialog(DialogID.ProductImport, { params: { barcode: detectedBarcode.value } });
  };

  const openBoxLabels = () => {
    closeDialog(DialogID.Scanner);
    navigateTo("/box/labels");
  };

  function leaveFor(to: Parameters<typeof navigateTo>[0]) {
    closeDialog(DialogID.Scanner);
    navigateTo(to);
  }

  async function handleScan(raw: string, format: BarcodeFormat) {
    const current = guard.ticket();
    const target = resolveScan(raw, rules.value, window.location.origin);
    if (target.kind === "navigate") {
      leaveFor(target.path);
      return;
    }

    let found = 0;
    let failed = false;
    try {
      found = (await findBoxEntities(api.items, { raw, codes: target.codes }, mode.value)).length;
    } catch (error) {
      console.error(error);
      failed = true;
    }
    // The scanner was closed or reopened while the server was asked.
    if (!current()) return;

    const box = { path: "/box", query: { scan: raw } };
    const isProduct = PRODUCT_FORMATS.includes(format);
    if (found) {
      leaveFor(box);
      return;
    }
    if (!isProduct && target.ruleMatched && !failed) {
      leaveFor(box);
      return;
    }
    if (!isProduct && target.path !== undefined) {
      if (failed) toast.error(t("box_code.scan.lookup_failed"));
      leaveFor(target.path);
      return;
    }

    if (isProduct) {
      detectedBarcode.value = raw;
      detectedBarcodeType.value = BarcodeFormat[format].replaceAll("_", "-");
    }
    errorMessage.value = failed ? t("box_code.scan.lookup_failed") : isProduct ? null : t("box_code.scan.no_match");
    // The camera keeps seeing this label; asking again would not change the answer.
    guard.markMissed(raw);
    loading.value = false;
  }

  const openArMode = () => {
    closeDialog(DialogID.Scanner);
    navigateTo("/scanner-ar");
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

      const devices = await codeReader.listVideoInputDevices();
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
    codeReader.reset();
    sources.value = [];
    selectedSource.value = null;
    loading.value = false;
  };

  watch(open, async isOpen => {
    guard.reset();
    loading.value = false;
    if (isOpen) {
      detectedBarcode.value = "";
      await startScanner();
    } else {
      stopScanner();
    }
  });

  watch(selectedSource, async newSource => {
    if (!open.value || !newSource) return;
    codeReader.reset();

    try {
      localStorage.setItem(LAST_USED_DEVICE_ID_KEY, newSource);
    } catch (e) {
      console.warn("failed to persist selected camera", e);
    }

    try {
      await codeReader.decodeFromVideoDevice(newSource, video.value!, (result, err) => {
        if (result && !loading.value && guard.shouldProcess(result.getText())) {
          loading.value = true;
          handleScan(result.getText(), result.getBarcodeFormat()).catch(error => {
            handleError(error);
            loading.value = false;
          });
        }
        if (err && !(err instanceof NotFoundException)) {
          console.error(err);
          handleError(err);
        }
      });
    } catch (err) {
      handleError(err);
    }
  });

  onUnmounted(() => {
    guard.reset();
    stopScanner();
  });
</script>
