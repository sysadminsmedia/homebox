import { onUnmounted, ref, watch, type Ref } from "vue";
import { BrowserMultiFormatReader, NotFoundException, type Result } from "@zxing/library";
import { useI18n } from "vue-i18n";

const LAST_USED_DEVICE_ID_KEY = "homebox:lastUsedDeviceId";

export type CodeScannerOptions = {
  /** The <video> element the camera preview is rendered into. */
  video: Ref<HTMLVideoElement | undefined>;
  /** The camera runs while this is true and is released when it turns false. */
  active: Ref<boolean>;
  /**
   * Called once per decoded code. Further reads are ignored until the handler
   * calls `resume()` (or the scanner is restarted), so one physical scan never
   * fires twice.
   */
  onResult: (result: Result) => void | Promise<void>;
};

/**
 * Camera + barcode/QR decoding shared by the scanner dialog and the inline
 * scanner of the external code field. Remembers the last used camera and
 * prefers a back-facing one.
 */
export function useCodeScanner(opts: CodeScannerOptions) {
  const { t } = useI18n();

  const sources = ref<MediaDeviceInfo[]>([]);
  const selectedSource = ref<string | null>(null);
  const errorMessage = ref<string | null>(null);
  const busy = ref(false);
  const codeReader = new BrowserMultiFormatReader();

  const handleError = (error: unknown) => {
    console.error("Scanner error:", error);
    errorMessage.value = t("scanner.error");
  };

  const start = async () => {
    errorMessage.value = null;
    busy.value = false;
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

  const stop = () => {
    codeReader.reset();
    sources.value = [];
    selectedSource.value = null;
    busy.value = false;
  };

  /** Accept the next decoded code. */
  const resume = () => {
    busy.value = false;
  };

  watch(
    opts.active,
    async isActive => {
      if (isActive) {
        await start();
      } else {
        stop();
      }
    },
    { immediate: true }
  );

  watch(selectedSource, async newSource => {
    if (!opts.active.value || !newSource) return;
    codeReader.reset();

    try {
      localStorage.setItem(LAST_USED_DEVICE_ID_KEY, newSource);
    } catch (e) {
      console.warn("failed to persist selected camera", e);
    }

    try {
      await codeReader.decodeFromVideoDevice(newSource, opts.video.value!, (result, err) => {
        if (result && !busy.value) {
          busy.value = true;
          void opts.onResult(result);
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

  onUnmounted(stop);

  return { sources, selectedSource, errorMessage, busy, resume, handleError };
}
