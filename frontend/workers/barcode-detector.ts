import { BarcodeDetector, type BarcodeFormat } from "barcode-detector";

interface DetectRequest {
  type: "detect";
  frame: ImageBitmap;
  id: number;
}

/** Asks for other formats than the default QR codes. */
interface ConfigureRequest {
  type: "configure";
  formats: BarcodeFormat[];
}

interface ConfiguredMessage {
  type: "configured";
}

interface DetectResult {
  type: "result";
  id: number;
  barcodes: Array<{
    rawValue: string;
    format: string;
    boundingBox: { x: number; y: number; width: number; height: number };
    cornerPoints: Array<{ x: number; y: number }>;
  }>;
  /** Set when detection threw, which is not the same as finding nothing. */
  error?: string;
}

interface ReadyMessage {
  type: "ready";
}

interface ErrorMessage {
  type: "error";
  message: string;
}

export type WorkerMessage = DetectRequest | ConfigureRequest;
export type WorkerResponse = DetectResult | ReadyMessage | ErrorMessage | ConfiguredMessage;

let detector: BarcodeDetector | null = null;

type Formats = NonNullable<ConstructorParameters<typeof BarcodeDetector>[0]>["formats"];

/** QR and DataMatrix, as far as this detector supports them. */
async function detectorFormats(): Promise<Formats> {
  try {
    const supported = await BarcodeDetector.getSupportedFormats();
    const formats = (["qr_code", "data_matrix"] as const).filter(format => supported.includes(format));
    if (formats.length) return formats;
  } catch (e) {
    console.debug("[AR] could not list barcode formats", e);
  }
  return ["qr_code"];
}

async function init() {
  try {
    detector = new BarcodeDetector({ formats: await detectorFormats() });
    self.postMessage({ type: "ready" } satisfies ReadyMessage);
  } catch (e) {
    self.postMessage({ type: "error", message: `BarcodeDetector init failed: ${e}` } satisfies ErrorMessage);
  }
}

self.onmessage = async (event: MessageEvent<WorkerMessage>) => {
  const msg = event.data;

  if (msg.type === "configure") {
    try {
      detector = new BarcodeDetector({ formats: msg.formats });
      // The WASM loads on first use; do it now so a failure is reported.
      await detector.detect(new ImageData(1, 1));
      self.postMessage({ type: "configured" } satisfies ConfiguredMessage);
    } catch (e) {
      self.postMessage({ type: "error", message: `BarcodeDetector configure failed: ${e}` } satisfies ErrorMessage);
    }
    return;
  }

  if (msg.type === "detect") {
    if (!detector) {
      self.postMessage({ type: "result", id: msg.id, barcodes: [] } satisfies DetectResult);
      msg.frame.close();
      return;
    }

    try {
      const results = await detector.detect(msg.frame);

      const barcodes = results.map(b => ({
        rawValue: b.rawValue,
        format: b.format,
        boundingBox: {
          x: b.boundingBox.x,
          y: b.boundingBox.y,
          width: b.boundingBox.width,
          height: b.boundingBox.height,
        },
        cornerPoints: Array.from(b.cornerPoints).map(p => ({ x: p.x, y: p.y })),
      }));

      self.postMessage({ type: "result", id: msg.id, barcodes } satisfies DetectResult);
    } catch (e) {
      self.postMessage({ type: "result", id: msg.id, barcodes: [], error: String(e) } satisfies DetectResult);
    } finally {
      msg.frame.close();
    }
  }
};

init();
