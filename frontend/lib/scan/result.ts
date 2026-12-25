import type { ReaderOptions, ReadResult } from "zxing-wasm/reader";

export interface DetectedBarcode {
  rawValue: string;
  format: string;
  boundingBox: { x: number; y: number; width: number; height: number };
  cornerPoints: Array<{ x: number; y: number }>;
}

/**
 * Default ZXing-C++ reader options shared by all scanners:
 * - `formats: []` enables every readable 1D and 2D symbology.
 * - `textMode: "Plain"` preserves raw payloads (GS1, control chars) without HRI rewriting.
 * - `tryHarder`, `tryRotate`, `tryInvert`, and `tryDownscale` handle real-world camera frames
 *   including vertical/upside-down Code 128 and high-resolution sensors.
 */
export const DEFAULT_READER_OPTIONS: ReaderOptions = {
  formats: [],
  textMode: "Plain",
  tryHarder: true,
  tryRotate: true,
  tryInvert: true,
  tryDownscale: true,
  maxNumberOfSymbols: 10,
  eanAddOnSymbol: "Ignore",
};

/** Maps ZXing-C++ read results to our normalized barcode shape. */
export function mapReadResults(results: ReadResult[]): DetectedBarcode[] {
  const barcodes: DetectedBarcode[] = [];
  for (const r of results) {
    if (!r.isValid || !r.text) continue;
    let format: string = r.format;
    let rawValue = r.text;
    // ZXing-C++ reports 12-digit UPC-A codes as 13-digit leading-zero EAN13.
    // Normalize back to 12-digit UPCA so saved 12-digit box codes and rules keep matching.
    if (format === "EAN13" && rawValue.length === 13 && rawValue.startsWith("0")) {
      format = "UPCA";
      rawValue = rawValue.slice(1);
    }
    const { topLeft, topRight, bottomRight, bottomLeft } = r.position;
    const cornerPoints = [
      { x: topLeft.x, y: topLeft.y },
      { x: topRight.x, y: topRight.y },
      { x: bottomRight.x, y: bottomRight.y },
      { x: bottomLeft.x, y: bottomLeft.y },
    ];
    const xs = cornerPoints.map(p => p.x);
    const ys = cornerPoints.map(p => p.y);
    const minX = Math.min(...xs);
    const minY = Math.min(...ys);
    const maxX = Math.max(...xs);
    const maxY = Math.max(...ys);
    barcodes.push({
      rawValue,
      format,
      boundingBox: {
        x: minX,
        y: minY,
        width: Math.max(0, maxX - minX),
        height: Math.max(0, maxY - minY),
      },
      cornerPoints,
    });
  }
  return barcodes;
}
