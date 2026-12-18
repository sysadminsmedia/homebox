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
  // Lists the cameras. Decoding uses one reader per camera session (below).
  const codeReader = new BrowserMultiFormatReader();
  // The reader of the current camera session. ZXing keeps its decode loop's
  // stop flag on the reader, and reset() leaves the listener that waits for
  // the video's "playing" event in place: a session superseded while it
  // waits can still start its loop on the next "playing" event. With its
  // own reader that loop stops itself at its first result and can't stop or
  // restart the current one.
  let sessionReader: BrowserMultiFormatReader | null = null;
  // Every start/stop and every camera switch gets a new number. Work that
  // finishes after a newer one began (camera still being acquired when the
  // scanner closes, results of a previous camera) is discarded, and a camera
  // stream it opened is stopped. ZXing's reset() can't cancel an acquisition
  // that is already in progress.
  let session = 0;

  /** Stop any camera stream attached to the preview and detach it. */
  const releaseVideo = () => {
    const video = opts.video.value;
    const stream = video?.srcObject;
    if (stream && typeof (stream as MediaStream).getTracks === "function") {
      (stream as MediaStream).getTracks().forEach(track => track.stop());
    }
    if (video) video.srcObject = null;
  };

  const handleError = (error: unknown) => {
    console.error("Scanner error:", error);
    errorMessage.value = t("scanner.error");
  };

  const start = async () => {
    const mySession = ++session;
    const stale = () => mySession !== session || !opts.active.value;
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
        if (stale()) return;
      } catch (err: unknown) {
        if (stale()) return;
        if (err instanceof Error && err.name === "NotAllowedError") {
          errorMessage.value = t("scanner.permission_denied");
          return;
        }
        throw err;
      }

      const devices = await codeReader.listVideoInputDevices();
      if (stale()) return;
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
      if (!stale()) handleError(err);
    }
  };

  const stop = () => {
    session++;
    sessionReader?.reset();
    sessionReader = null;
    releaseVideo();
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
    const mySession = ++session;
    const stale = () => mySession !== session || !opts.active.value;
    sessionReader?.reset();
    const reader = new BrowserMultiFormatReader();
    sessionReader = reader;

    try {
      localStorage.setItem(LAST_USED_DEVICE_ID_KEY, newSource);
    } catch (e) {
      console.warn("failed to persist selected camera", e);
    }

    // Open the camera here rather than in ZXing, so this session owns its
    // stream: if a newer session started (camera switch, close, reopen) while
    // it was being opened, only this stream is stopped and the current one
    // is left alone.
    let stream: MediaStream;
    try {
      stream = await navigator.mediaDevices.getUserMedia({ video: { deviceId: { exact: newSource } } });
    } catch (err) {
      if (!stale()) handleError(err);
      return;
    }
    const releaseOwn = () => {
      stream.getTracks().forEach(track => track.stop());
      const video = opts.video.value;
      if (video && video.srcObject === stream) video.srcObject = null;
    };
    if (stale()) {
      releaseOwn();
      return;
    }

    try {
      await reader.decodeFromStream(stream, opts.video.value!, (result, err) => {
        if (stale()) {
          // Superseded: end this session's loop (its own reader only).
          reader.stopContinuousDecode();
          return;
        }
        if (result && !busy.value) {
          busy.value = true;
          void opts.onResult(result);
        }
        if (err && !(err instanceof NotFoundException)) {
          console.error(err);
          handleError(err);
        }
      });
      // Superseded while the stream was being attached: release it.
      if (stale()) releaseOwn();
    } catch (err) {
      if (stale()) releaseOwn();
      else handleError(err);
    }
  });

  onUnmounted(stop);

  return { sources, selectedSource, errorMessage, busy, resume, handleError };
}
