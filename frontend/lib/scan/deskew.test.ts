import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { describe, expect, it, vi } from "vitest";
import { prepareZXingModule, readBarcodes } from "zxing-wasm/reader";
import { renderBarcode } from "../../test/e2e/barcode";
import { createDeskewReader, DESKEW_ANGLES, rotateFrame, type PixelFrame } from "./deskew";
import { DEFAULT_READER_OPTIONS, mapReadResults, type DetectedBarcode } from "./result";

const require = createRequire(import.meta.url);
const wasm = readFileSync(require.resolve("zxing-wasm/reader/zxing_reader.wasm"));
prepareZXingModule({
  overrides: {
    wasmBinary: wasm.buffer.slice(wasm.byteOffset, wasm.byteOffset + wasm.byteLength),
  },
});

const read = async (frame: PixelFrame) =>
  mapReadResults(await readBarcodes(frame as ImageData, DEFAULT_READER_OPTIONS));

/** A wide, short 1D tape label, with quiet zones, against a camera-sized backdrop. */
async function tapeLabel(): Promise<PixelFrame> {
  const symbol = await renderBarcode("123-456", "Code128");
  const width = 640;
  const height = 480;
  const data = new Uint8ClampedArray(width * height * 4).fill(255);
  const labelWidth = 448;
  for (let y = 0; y < 34; y++) {
    for (let x = 0; x < labelWidth; x++) {
      const v =
        symbol.pixels[Math.floor(symbol.height / 2) * symbol.width + Math.floor((x * symbol.width) / labelWidth)]!;
      const i = 4 * ((180 + y) * width + 96 + x);
      data[i] = data[i + 1] = data[i + 2] = v;
    }
  }
  return { width, height, data };
}

describe("barcode deskew", () => {
  it.each([11, -11])("reads short Code 128 labels tilted %d degrees using the real WASM reader", async degrees => {
    const straight = await tapeLabel();
    const tilted = rotateFrame(straight, degrees)!.frame;
    expect(await read(tilted)).toEqual([]);
    const decode = createDeskewReader(read);
    let result: DetectedBarcode[] = [];
    for (let i = 0; i < DESKEW_ANGLES.length && !result.length; i++) result = await decode(tilted);
    expect(result).toHaveLength(1);
    expect(result[0]).toMatchObject({
      rawValue: "123-456",
      format: "Code128",
    });
    // Geometry is in the incoming tilted frame, not the extra-rotated canvas.
    expect(result[0]!.boundingBox.width).toBeGreaterThan(300);
    expect(result[0]!.boundingBox.height).toBeGreaterThan(45);
    for (const p of result[0]!.cornerPoints) {
      expect(p.x).toBeGreaterThan(0);
      expect(p.x).toBeLessThan(tilted.width);
      expect(p.y).toBeGreaterThan(0);
      expect(p.y).toBeLessThan(tilted.height);
    }
  });

  it("returns ordinary detections directly without extra passes", async () => {
    const straight = await tapeLabel();
    const original = await read(straight);
    expect(original[0]?.rawValue).toBe("123-456");
    const reader = vi.fn(async () => original);
    expect(await createDeskewReader(reader)(straight)).toBe(original);
    expect(reader).toHaveBeenCalledOnce();
    expect(reader).toHaveBeenCalledWith(straight);
  });

  it("attempts only one extra angle per empty frame and cycles the four angles", async () => {
    const frame = { width: 24, height: 15, data: new Uint8ClampedArray(24 * 15 * 4).fill(255) };
    frame.data[40] = 0;
    const reader = vi.fn<(frame: PixelFrame) => Promise<DetectedBarcode[]>>(async () => []);
    const decode = createDeskewReader(reader);
    for (const angle of [...DESKEW_ANGLES, DESKEW_ANGLES[0]]) {
      reader.mockClear();
      expect(await decode(frame)).toEqual([]);
      expect(reader).toHaveBeenCalledTimes(2);
      expect(reader.mock.calls[0]![0]).toBe(frame);
      expect(reader.mock.calls[1]![0]).toEqual(rotateFrame(frame, angle)!.frame);
    }
  });

  it("skips expensive extra rotations of oversized camera frames", async () => {
    const frame = { width: 3840, height: 2160, data: new Uint8ClampedArray(0) };
    const reader = vi.fn(async (): Promise<DetectedBarcode[]> => []);
    expect(await createDeskewReader(reader)(frame)).toEqual([]);
    expect(reader).toHaveBeenCalledOnce();
  });
});
