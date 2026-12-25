import { prepareZXingModule, readBarcodes, type ReaderOptions } from "zxing-wasm/reader";
import wasmUrl from "zxing-wasm/reader/zxing_reader.wasm?url";
import { createDeskewReader } from "../lib/scan/deskew";
import { DEFAULT_READER_OPTIONS, mapReadResults, type DetectedBarcode } from "../lib/scan/result";

interface DetectBitmapRequest {
  type: "detect";
  id: number;
  frame: ImageBitmap;
}

interface DetectImageDataRequest {
  type: "detect";
  id: number;
  imageData: ImageData;
}

interface ConfigureRequest {
  type: "configure";
  options: Partial<ReaderOptions>;
}

interface ReadyMessage {
  type: "ready";
  hasOffscreenCanvas: boolean;
}

interface ConfiguredMessage {
  type: "configured";
}

interface DetectResult {
  type: "result";
  id: number;
  barcodes: DetectedBarcode[];
  /** Set when detection threw, which is not the same as finding nothing. */
  error?: string;
}

interface ErrorMessage {
  type: "error";
  message: string;
}

export type WorkerMessage = DetectBitmapRequest | DetectImageDataRequest | ConfigureRequest;
export type WorkerResponse = ReadyMessage | ConfiguredMessage | DetectResult | ErrorMessage;

let ready = false;
let readerOptions: ReaderOptions = { ...DEFAULT_READER_OPTIONS };
const decodeFrame = createDeskewReader(async frame => {
  // ZXing accepts ImageData-shaped RGBA input; the fallback does not need a canvas.
  const results = await readBarcodes(frame as ImageData, readerOptions);
  return mapReadResults(results);
});

let canvas: OffscreenCanvas | null = null;
let ctx: OffscreenCanvasRenderingContext2D | null = null;
if (typeof OffscreenCanvas !== "undefined") {
  try {
    canvas = new OffscreenCanvas(1, 1);
    ctx = canvas.getContext("2d", { willReadFrequently: true });
  } catch {
    canvas = null;
    ctx = null;
  }
}
const hasOffscreenCanvas = Boolean(canvas && ctx);

function bitmapToImageData(frame: ImageBitmap): ImageData {
  if (!canvas || !ctx) {
    throw new Error("OffscreenCanvas 2D context is unavailable in barcode worker");
  }
  if (canvas.width !== frame.width || canvas.height !== frame.height) {
    canvas.width = frame.width;
    canvas.height = frame.height;
  }
  ctx.drawImage(frame, 0, 0);
  return ctx.getImageData(0, 0, frame.width, frame.height);
}

async function init() {
  try {
    await prepareZXingModule({
      overrides: {
        locateFile: (path, prefix) => (path.endsWith(".wasm") ? wasmUrl : prefix + path),
      },
      fireImmediately: true,
    });
    ready = true;
    self.postMessage({ type: "ready", hasOffscreenCanvas } satisfies ReadyMessage);
  } catch (e) {
    self.postMessage({ type: "error", message: `zxing-wasm init failed: ${e}` } satisfies ErrorMessage);
  }
}

self.onmessage = async (event: MessageEvent<WorkerMessage>) => {
  const msg = event.data;

  if (msg.type === "configure") {
    readerOptions = { ...DEFAULT_READER_OPTIONS, ...msg.options };
    self.postMessage({ type: "configured" } satisfies ConfiguredMessage);
    return;
  }

  if (msg.type === "detect") {
    const bitmap = "frame" in msg ? msg.frame : null;
    try {
      if (!ready) {
        self.postMessage({
          type: "result",
          id: msg.id,
          barcodes: [],
          error: "barcode worker not ready",
        } satisfies DetectResult);
        return;
      }

      const imageData = bitmap ? bitmapToImageData(bitmap) : (msg as DetectImageDataRequest).imageData;
      const barcodes = await decodeFrame(imageData);
      self.postMessage({ type: "result", id: msg.id, barcodes } satisfies DetectResult);
    } catch (e) {
      self.postMessage({ type: "result", id: msg.id, barcodes: [], error: String(e) } satisfies DetectResult);
    } finally {
      bitmap?.close();
    }
  }
};

void init();
