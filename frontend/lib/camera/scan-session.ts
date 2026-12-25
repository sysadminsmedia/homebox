/**
 * One camera and decode loop at a time for the scanner dialog and inline box
 * camera scan. Opening a camera and attaching it are both slow, so anything
 * overtaken by a later start or a stop is shut down instead of being left
 * running.
 */
import {
  acquireBarcodeDecoder,
  BarcodeDecoderFatalError,
  type BarcodeDecoder,
  type DetectedBarcode,
} from "../scan/decoder";
import { acquireStream } from "./stream";

const DEFAULT_INTERVAL = 100;

export interface ScanSessionOptions {
  intervalMs?: number;
  media?: Pick<MediaDevices, "getUserMedia">;
}

export function createScanSession(
  createDecoder: () => BarcodeDecoder = acquireBarcodeDecoder,
  options: ScanSessionOptions = {}
) {
  const intervalMs = options.intervalMs ?? DEFAULT_INTERVAL;
  let session = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let decoder: BarcodeDecoder | null = null;
  let stream: MediaStream | null = null;
  let attachedVideo: HTMLVideoElement | null = null;

  function stop() {
    session++;
    clearTimeout(timer);
    timer = undefined;
    decoder?.dispose();
    decoder = null;
    stream?.getTracks().forEach(t => t.stop());
    stream = null;
    if (attachedVideo) {
      attachedVideo.srcObject = null;
      attachedVideo = null;
    }
  }

  async function runLoop(
    mine: number,
    video: HTMLVideoElement,
    activeDecoder: BarcodeDecoder,
    decoderReady: Promise<void>,
    onDetect: (barcodes: DetectedBarcode[]) => void,
    onError?: (error: unknown) => void
  ) {
    try {
      await decoderReady;
    } catch (error) {
      if (session !== mine) return;
      stop();
      onError?.(error);
      return;
    }

    const tick = () => {
      if (session !== mine) return;
      timer = setTimeout(async () => {
        if (session !== mine) return;
        try {
          if (video.readyState >= 2) {
            const barcodes = await activeDecoder.decode(video);
            if (session !== mine) return;
            if (barcodes.length > 0) onDetect(barcodes);
          }
        } catch (error) {
          if (session !== mine) return;
          if (error instanceof BarcodeDecoderFatalError) {
            stop();
            onError?.(error);
            return;
          }
          console.debug("[scanner] frame skipped", error);
        }
        if (session === mine) tick();
      }, intervalMs);
    };

    if (session === mine) tick();
  }

  /**
   * Starts the camera preview and decode loop. Resolves `true` as soon as video
   * is playing (without waiting for WASM warm-up so torch detection is immediate),
   * or `false` if a later `start()` or `stop()` took over.
   */
  async function start(
    constraints: MediaStreamConstraints,
    video: HTMLVideoElement,
    onDetect: (barcodes: DetectedBarcode[]) => void,
    onError?: (error: unknown) => void
  ): Promise<boolean> {
    stop();
    const mine = session;
    const isCurrent = () => session === mine;

    const nextDecoder = createDecoder();
    decoder = nextDecoder;
    // Warm up WASM in parallel with camera acquisition; attach a no-op handler
    // so a failure during permission prompt is never an unhandled rejection.
    const decoderReady = nextDecoder.ready();
    decoderReady.catch(() => {});

    let acquired: MediaStream | null = null;
    try {
      acquired = await acquireStream(constraints, isCurrent, options.media);
      if (!acquired) {
        nextDecoder.dispose();
        return false;
      }
      stream = acquired;
      attachedVideo = video;
      video.srcObject = acquired;
      video.muted = true;
      video.playsInline = true;
      video.setAttribute?.("playsinline", "true");
      await video.play();

      if (!isCurrent()) {
        acquired.getTracks().forEach(t => t.stop());
        if (video.srcObject === acquired) video.srcObject = null;
        nextDecoder.dispose();
        return false;
      }

      void runLoop(mine, video, nextDecoder, decoderReady, onDetect, onError);
      return true;
    } catch (error) {
      if (!isCurrent()) {
        acquired?.getTracks().forEach(t => t.stop());
        if (acquired && video.srcObject === acquired) video.srcObject = null;
        nextDecoder.dispose();
        return false;
      }
      stop();
      throw error;
    }
  }

  return { start, stop };
}
