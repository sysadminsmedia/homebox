import type { WorkerResponse } from "../../workers/barcode-detector";
import type { DetectedBarcode } from "./result";

export type { DetectedBarcode };

/** Generous startup timeout for cold mobile fetches of the ~959 KiB local WASM binary. */
export const START_TIMEOUT = 20_000;
/** Per-frame timeout owned by the worker slot so a hung worker is always replaced. */
export const FRAME_TIMEOUT = 10_000;
/** Number of worker recreations allowed after transient runtime crashes before escalating. */
export const MAX_RECOVERIES = 2;

export class BarcodeDecoderFatalError extends Error {
  constructor(message: string, options?: { cause?: unknown }) {
    super(message, options);
    this.name = "BarcodeDecoderFatalError";
  }
}

export interface BarcodeDecoder {
  /** Ensures the underlying worker is initialized; throws BarcodeDecoderFatalError on failure. */
  ready(): Promise<void>;
  /** Decodes all barcodes visible in the current video frame. */
  decode(video: HTMLVideoElement): Promise<DetectedBarcode[]>;
  /** Detaches this consumer without tearing down a healthy shared worker. */
  dispose(): void;
}

export interface BarcodeDecoderPool {
  acquire(): BarcodeDecoder;
  /** Terminates any live worker (used by tests or full resets). */
  shutdown(): void;
}

export interface DecoderPoolOptions {
  startTimeoutMs?: number;
  frameTimeoutMs?: number;
  maxRecoveries?: number;
  /** Custom ImageData capture hook (defaults to reusable off-DOM canvas). */
  captureImageData?: (video: HTMLVideoElement) => ImageData | null;
}

interface PendingFrame {
  id: number;
  timer: ReturnType<typeof setTimeout>;
  resolve: (barcodes: DetectedBarcode[]) => void;
  reject: (reason: unknown) => void;
}

interface WorkerSlot {
  readonly hasOffscreenCanvas: boolean;
  readonly dead: boolean;
  readonly idle: Promise<void>;
  detectBitmap(frame: ImageBitmap): Promise<DetectedBarcode[]>;
  detectImageData(imageData: ImageData): Promise<DetectedBarcode[]>;
  kill(reason: unknown): void;
}

function createCanvasCapturer(): (video: HTMLVideoElement) => ImageData | null {
  let canvas: HTMLCanvasElement | null = null;
  let ctx: CanvasRenderingContext2D | null = null;

  return video => {
    const width = video.videoWidth;
    const height = video.videoHeight;
    if (!width || !height) return null;
    if (!canvas) {
      canvas = document.createElement("canvas");
      ctx = canvas.getContext("2d", { willReadFrequently: true });
    }
    if (!ctx) return null;
    if (canvas.width !== width || canvas.height !== height) {
      canvas.width = width;
      canvas.height = height;
    }
    ctx.drawImage(video, 0, 0, width, height);
    return ctx.getImageData(0, 0, width, height);
  };
}

function startWorkerSlot(worker: Worker, startTimeoutMs: number, frameTimeoutMs: number): Promise<WorkerSlot> {
  return new Promise((resolveReady, rejectReady) => {
    let initialized = false;
    let dead = false;
    let hasOffscreenCanvas = false;
    let nextId = 0;
    let pending: PendingFrame | null = null;
    let idlePromise: Promise<void> = Promise.resolve();
    let resolveIdle: (() => void) | null = null;

    const finishIdle = () => {
      resolveIdle?.();
      resolveIdle = null;
    };

    const kill = (reason: unknown) => {
      if (dead) return;
      dead = true;
      clearTimeout(startTimer);
      worker.onmessage = null;
      worker.onerror = null;
      try {
        worker.terminate();
      } catch {
        // Ignore terminate errors on mocked or already-closed workers.
      }
      if (pending) {
        clearTimeout(pending.timer);
        const current = pending;
        pending = null;
        current.reject(reason);
      }
      finishIdle();
      if (!initialized) rejectReady(reason);
    };

    const startTimer = setTimeout(() => {
      kill(new Error("barcode worker startup timed out"));
    }, startTimeoutMs);

    const sendFrame = (
      message:
        { type: "detect"; id: number; frame: ImageBitmap } | { type: "detect"; id: number; imageData: ImageData },
      transfer: Transferable[]
    ): Promise<DetectedBarcode[]> => {
      if (dead) return Promise.reject(new Error("barcode worker is terminated"));
      if (pending) return Promise.reject(new Error("barcode worker already busy"));

      idlePromise = new Promise<void>(resolve => {
        resolveIdle = resolve;
      });

      return new Promise<DetectedBarcode[]>((resolve, reject) => {
        const timer = setTimeout(() => {
          kill(new Error("barcode worker frame timed out"));
        }, frameTimeoutMs);

        pending = {
          id: message.id,
          timer,
          resolve: barcodes => {
            clearTimeout(timer);
            pending = null;
            finishIdle();
            resolve(barcodes);
          },
          reject: reason => {
            clearTimeout(timer);
            pending = null;
            finishIdle();
            reject(reason);
          },
        };

        try {
          worker.postMessage(message, transfer);
        } catch (err) {
          kill(err);
        }
      });
    };

    const slot: WorkerSlot = {
      get hasOffscreenCanvas() {
        return hasOffscreenCanvas;
      },
      get dead() {
        return dead;
      },
      get idle() {
        return idlePromise;
      },
      detectBitmap(frame: ImageBitmap) {
        return sendFrame({ type: "detect", id: ++nextId, frame }, [frame]);
      },
      detectImageData(imageData: ImageData) {
        const transfer = imageData.data?.buffer ? [imageData.data.buffer] : [];
        return sendFrame({ type: "detect", id: ++nextId, imageData }, transfer);
      },
      kill,
    };

    worker.onerror = event => {
      const msg = event instanceof ErrorEvent && event.message ? event.message : "barcode worker error";
      kill(new Error(msg));
    };

    worker.onmessage = (event: MessageEvent<WorkerResponse>) => {
      const msg = event.data;
      if (msg.type === "ready") {
        clearTimeout(startTimer);
        initialized = true;
        hasOffscreenCanvas = msg.hasOffscreenCanvas;
        resolveReady(slot);
      } else if (msg.type === "error") {
        kill(new Error(msg.message));
      } else if (msg.type === "result") {
        if (!pending || pending.id !== msg.id) return;
        if (msg.error) {
          kill(new Error(msg.error));
        } else {
          pending.resolve(msg.barcodes);
        }
      }
    };
  });
}

/**
 * Manages a single reusable WASM worker shared across camera switches and
 * dialog reopenings, with bounded recovery on crashes/timeouts and automatic
 * ImageBitmap -> ImageData fallback.
 */
export function createBarcodeDecoderPool(
  createWorker: () => Worker,
  options: DecoderPoolOptions = {}
): BarcodeDecoderPool {
  const startTimeoutMs = options.startTimeoutMs ?? START_TIMEOUT;
  const frameTimeoutMs = options.frameTimeoutMs ?? FRAME_TIMEOUT;
  const maxRecoveries = options.maxRecoveries ?? MAX_RECOVERIES;
  const captureImageData = options.captureImageData ?? createCanvasCapturer();

  let slotPromise: Promise<WorkerSlot> | null = null;
  let activeSlot: WorkerSlot | null = null;
  let forceImageData = false;
  let queue: Promise<void> = Promise.resolve();

  /** Serializes concurrent consumers before frame capture and worker submission. */
  async function withTurn<T>(fn: () => Promise<T>): Promise<T> {
    const prev = queue;
    let release!: () => void;
    queue = new Promise<void>(resolve => {
      release = resolve;
    });
    await prev;
    try {
      return await fn();
    } finally {
      release();
    }
  }

  function ensureSlot(): Promise<WorkerSlot> {
    if (activeSlot && !activeSlot.dead) return Promise.resolve(activeSlot);
    if (slotPromise) return slotPromise;

    let worker: Worker;
    try {
      worker = createWorker();
    } catch (cause) {
      return Promise.reject(new BarcodeDecoderFatalError("failed to create barcode worker", { cause }));
    }

    const starting = startWorkerSlot(worker, startTimeoutMs, frameTimeoutMs)
      .then(slot => {
        // Only keep as active if this startup wasn't superseded by shutdown().
        if (slotPromise === starting) activeSlot = slot;
        else slot.kill(new Error("barcode worker superseded"));
        return slot;
      })
      .catch(cause => {
        // Discard rejected startup promise so retries (e.g. AR Retry button or reopen) start fresh.
        if (slotPromise === starting) {
          slotPromise = null;
          activeSlot = null;
        }
        throw new BarcodeDecoderFatalError(cause instanceof Error ? cause.message : String(cause), { cause });
      });

    slotPromise = starting;
    return starting;
  }

  function clearSlot(slot: WorkerSlot) {
    if (activeSlot === slot) activeSlot = null;
    slotPromise = null;
  }

  function acquire(): BarcodeDecoder {
    let disposed = false;
    let consecutiveFailures = 0;

    return {
      async ready() {
        if (disposed) return;
        await ensureSlot();
      },

      decode(video: HTMLVideoElement): Promise<DetectedBarcode[]> {
        if (disposed) return Promise.resolve([]);
        return withTurn(async () => {
          if (disposed) return [];
          const slot = await ensureSlot();
          if (disposed) return [];

          // Wait for any previous detached session's in-flight frame (bounded by slot's own FRAME_TIMEOUT).
          await slot.idle.catch(() => {});
          if (disposed) return [];
          if (slot.dead) {
            clearSlot(slot);
            throw new Error("barcode worker restarted");
          }

          let decodePromise: Promise<DetectedBarcode[]>;
          if (slot.hasOffscreenCanvas && !forceImageData && typeof createImageBitmap === "function") {
            let bitmap: ImageBitmap | null = null;
            try {
              bitmap = await createImageBitmap(video);
            } catch {
              // Fall back to main-thread canvas ImageData capture for the same WASM worker.
              forceImageData = true;
            }
            if (disposed) {
              bitmap?.close();
              return [];
            }
            if (bitmap) {
              decodePromise = slot.detectBitmap(bitmap);
            } else {
              const imageData = captureImageData(video);
              if (!imageData) return [];
              decodePromise = slot.detectImageData(imageData);
            }
          } else {
            const imageData = captureImageData(video);
            if (!imageData) return [];
            decodePromise = slot.detectImageData(imageData);
          }

          try {
            const barcodes = await decodePromise;
            consecutiveFailures = 0;
            return disposed ? [] : barcodes;
          } catch (cause) {
            if (slot.dead) clearSlot(slot);
            if (disposed) return [];
            consecutiveFailures++;
            if (consecutiveFailures > maxRecoveries) {
              throw new BarcodeDecoderFatalError(cause instanceof Error ? cause.message : String(cause), { cause });
            }
            throw cause;
          }
        });
      },

      dispose() {
        disposed = true;
      },
    };
  }

  function shutdown() {
    const slot = activeSlot;
    activeSlot = null;
    slotPromise = null;
    slot?.kill(new Error("barcode decoder pool shut down"));
  }

  return { acquire, shutdown };
}

let sharedPool: BarcodeDecoderPool | null = null;

/** Returns a session handle backed by the app-wide shared WASM barcode worker. */
export function acquireBarcodeDecoder(): BarcodeDecoder {
  sharedPool ??= createBarcodeDecoderPool(
    () => new Worker(new URL("../../workers/barcode-detector.ts", import.meta.url), { type: "module" })
  );
  return sharedPool.acquire();
}
