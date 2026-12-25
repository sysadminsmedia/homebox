import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { prepareZXingModule, writeBarcode, type WriteInputBarcodeFormat } from "zxing-wasm/writer";

const require = createRequire(import.meta.url);
const writerWasm = readFileSync(require.resolve("zxing-wasm/writer/zxing_writer.wasm"));

prepareZXingModule({
  overrides: {
    wasmBinary: writerWasm.buffer.slice(writerWasm.byteOffset, writerWasm.byteOffset + writerWasm.byteLength),
  },
});

export interface RasterBarcode {
  width: number;
  height: number;
  /** Row-major 0 (black) / 255 (white) luminance bytes. */
  pixels: number[];
}

/** Generates a 1D or 2D barcode with quiet zones using the local zxing-wasm writer. */
export async function renderBarcode(text: string, format: WriteInputBarcodeFormat = "QRCode"): Promise<RasterBarcode> {
  const result = await writeBarcode(text, {
    format,
    scale: 2,
    addQuietZones: true,
    withHRT: false,
  });
  if (result.error || !result.symbol) {
    throw new Error(`Failed to generate ${format} barcode for ${JSON.stringify(text)}: ${result.error}`);
  }
  const { width, height, data } = result.symbol;
  return { width, height, pixels: Array.from(data) };
}
