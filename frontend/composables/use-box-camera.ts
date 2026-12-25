import { onBeforeUnmount, ref, watch, type Ref } from "vue";
import { useDocumentVisibility } from "@vueuse/core";
import { setTorch as applyTorch, torchSupported } from "~~/lib/camera/torch";
import { acquireBarcodeDecoder, BarcodeDecoderFatalError, type BarcodeDecoder } from "~~/lib/scan/decoder";

/** Minimum time between frames sent to the shared WASM worker. */
const SCAN_INTERVAL = 100;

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
  let decoder: BarcodeDecoder | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let session = 0;
  let cameras: MediaDeviceInfo[] = [];
  let deviceId: string | null = null;

  function release() {
    onRelease();
    clearTimeout(timer);
    timer = undefined;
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
          const barcodes = await decoder.decode(video);
          if (mine !== session) return;
          if (barcodes.length > 0) onCodes(barcodes.map(b => b.rawValue));
        }
      } catch (e) {
        if (mine !== session) return;
        if (e instanceof BarcodeDecoderFatalError) {
          console.error("[box-finder] barcode decoder failed", e);
          release();
          error.value = "scanner.error";
          return;
        }
        console.debug("[box-finder] frame skipped", e);
      }
      if (mine === session) loop(mine);
    }, SCAN_INTERVAL);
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
    const nextDecoder = acquireBarcodeDecoder();
    decoder = nextDecoder;
    const decoderReady = nextDecoder.ready();
    decoderReady.catch(() => {});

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

      await decoderReady;
      if (mine !== session) return;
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
