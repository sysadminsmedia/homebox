import { onBeforeUnmount, ref, watch, type Ref } from "vue";
import { useDocumentVisibility } from "@vueuse/core";
import type { BarcodeFormat } from "barcode-detector";
import { setTorch as applyTorch, torchSupported } from "~~/lib/camera/torch";
import { withFallback, type Decoder } from "~~/lib/box-finder/decoder";
import { createFallbackDecoder } from "~~/lib/box-finder/fallback-decoder";
import { startWorkerDecoder } from "~~/lib/box-finder/worker-decoder";

const FORMATS: BarcodeFormat[] = [
  "qr_code",
  "data_matrix",
  "code_128",
  "code_39",
  "code_93",
  "codabar",
  "itf",
  "ean_13",
  "ean_8",
  "upc_a",
  "upc_e",
];

/** The fallback decodes on the main thread, so it leaves more room between passes. */
const FALLBACK_INTERVAL = 100;
/** How often to look again while there is no decoder interval to go by. */
const IDLE_INTERVAL = 100;

function fallbackDecoder(): Decoder {
  const decode = createFallbackDecoder();
  return { decode: async video => decode(video), interval: FALLBACK_INTERVAL, dispose: () => {} };
}

async function startDecoder(): Promise<Decoder> {
  try {
    const worker = new Worker(new URL("~~/workers/barcode-detector.ts", import.meta.url), { type: "module" });
    return withFallback(await startWorkerDecoder(worker, FORMATS), fallbackDecoder);
  } catch (e) {
    console.warn("[box-finder] using the fallback decoder", e);
    return fallbackDecoder();
  }
}

/**
 * Rear camera with continuous barcode decoding and, where offered, the torch.
 * `onRelease` runs while the old camera is still open, to end anything using it.
 */
export function useBoxCamera(
  videoRef: Ref<HTMLVideoElement | undefined>,
  onCodes: (values: string[]) => void,
  onRelease: () => void
) {
  const error = ref<string | null>(null);
  const isStarting = ref(false);
  const isScanning = ref(false);
  const hasTorch = ref(false);
  const canSwitch = ref(false);

  let stream: MediaStream | null = null;
  let decoder: Decoder | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let session = 0;
  let cameras: MediaDeviceInfo[] = [];
  let deviceId: string | null = null;

  function release() {
    onRelease();
    clearTimeout(timer);
    isStarting.value = false;
    isScanning.value = false;
    hasTorch.value = false;
    decoder?.dispose();
    decoder = null;
    // Stopping the track also turns the torch off.
    stream?.getTracks().forEach(track => track.stop());
    stream = null;
    if (videoRef.value) videoRef.value.srcObject = null;
  }

  function stop() {
    session++;
    release();
  }

  function loop(mine: number) {
    timer = setTimeout(async () => {
      const video = videoRef.value;
      if (mine !== session || !decoder || !video) return;
      try {
        if (video.readyState >= 2) {
          const values = await decoder.decode(video);
          if (mine !== session) return;
          if (values.length > 0) onCodes(values);
        }
      } catch (e) {
        console.debug("[box-finder] frame skipped", e);
      }
      if (mine === session) loop(mine);
    }, decoder?.interval ?? IDLE_INTERVAL);
  }

  async function start() {
    const mine = ++session;
    release();
    error.value = null;

    if (!navigator.mediaDevices?.getUserMedia) {
      error.value = "scanner.unsupported";
      return;
    }

    isStarting.value = true;
    try {
      const acquired = await navigator.mediaDevices.getUserMedia({
        video: {
          ...(deviceId ? { deviceId: { exact: deviceId } } : { facingMode: { ideal: "environment" } }),
          width: { ideal: 1920 },
          height: { ideal: 1080 },
        },
      });
      if (mine !== session) {
        acquired.getTracks().forEach(track => track.stop());
        return;
      }
      stream = acquired;

      const video = videoRef.value;
      if (!video) return;
      video.srcObject = acquired;
      await video.play();
      if (mine !== session) return;
      // Some browsers only report the torch once the camera is playing.
      hasTorch.value = torchSupported(acquired.getVideoTracks()[0]);

      const devices = await navigator.mediaDevices.enumerateDevices();
      if (mine !== session) return;
      cameras = devices.filter(d => d.kind === "videoinput");
      canSwitch.value = cameras.length > 1;

      const started = await startDecoder();
      if (mine !== session) {
        started.dispose();
        return;
      }
      decoder = started;
      isStarting.value = false;
      isScanning.value = true;
      loop(mine);
    } catch (e) {
      if (mine !== session) return;
      console.error("[box-finder] camera failed", e);
      release();
      deviceId = null;
      error.value = e instanceof Error && e.name === "NotAllowedError" ? "scanner.permission_denied" : "scanner.error";
    }
  }

  async function switchCamera() {
    if (cameras.length < 2) return;
    const current = stream?.getVideoTracks()[0]?.getSettings().deviceId;
    const index = cameras.findIndex(c => c.deviceId === current);
    deviceId = cameras[(index + 1) % cameras.length]!.deviceId;
    await start();
  }

  async function setTorch(on: boolean) {
    const track = stream?.getVideoTracks()[0];
    if (!track || !hasTorch.value) return;
    try {
      await applyTorch(track, on);
    } catch (e) {
      console.debug("[box-finder] torch unavailable", e);
    }
  }

  // The camera is released while the app is in the background.
  const visibility = useDocumentVisibility();
  watch(visibility, value => {
    if (value === "hidden") stop();
    else void start();
  });

  onBeforeUnmount(stop);

  return { error, isStarting, isScanning, hasTorch, canSwitch, start, stop, switchCamera, setTorch };
}
