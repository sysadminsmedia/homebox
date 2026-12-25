import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { afterEach, describe, expect, test, vi } from "vitest";
import { prepareZXingModule as prepareReader, readBarcodes } from "zxing-wasm/reader";
import { prepareZXingModule as prepareWriter, writeBarcode, type WriteInputBarcodeFormat } from "zxing-wasm/writer";
import { parseProductBarcode } from "../product-barcode";
import { BarcodeDecoderFatalError, createBarcodeDecoderPool, type DetectedBarcode } from "./decoder";
import { DEFAULT_READER_OPTIONS, mapReadResults } from "./result";

const require = createRequire(import.meta.url);
const readerWasm = readFileSync(require.resolve("zxing-wasm/reader/zxing_reader.wasm"));
const writerWasm = readFileSync(require.resolve("zxing-wasm/writer/zxing_writer.wasm"));

prepareReader({
  overrides: {
    wasmBinary: readerWasm.buffer.slice(readerWasm.byteOffset, readerWasm.byteOffset + readerWasm.byteLength),
  },
});
prepareWriter({
  overrides: {
    wasmBinary: writerWasm.buffer.slice(writerWasm.byteOffset, writerWasm.byteOffset + writerWasm.byteLength),
  },
});

const video = { videoWidth: 320, videoHeight: 240 } as HTMLVideoElement;

function fakeImageData(width = 4, height = 4): ImageData {
  return {
    width,
    height,
    data: new Uint8ClampedArray(width * height * 4),
    colorSpace: "srgb",
  } as ImageData;
}

interface FakeWorkerOptions {
  hasOffscreenCanvas?: boolean;
  failInit?: string;
  onDetect?: (msg: { id: number; frame?: unknown; imageData?: unknown }, reply: (data: object) => void) => void;
}

function makeFakeWorker(opts: FakeWorkerOptions = {}) {
  const terminated = vi.fn();
  const messages: unknown[] = [];
  const worker = {
    onmessage: null as ((event: { data: object }) => void) | null,
    onerror: null as ((event: unknown) => void) | null,
    terminate: terminated,
    postMessage(msg: { type: string; id?: number; frame?: unknown; imageData?: unknown }) {
      messages.push(msg);
      if (msg.type === "detect" && opts.onDetect) {
        opts.onDetect(msg as { id: number; frame?: unknown; imageData?: unknown }, data => {
          queueMicrotask(() => worker.onmessage?.({ data }));
        });
      }
    },
  };
  queueMicrotask(() => {
    if (opts.failInit) {
      worker.onmessage?.({ data: { type: "error", message: opts.failInit } });
    } else {
      worker.onmessage?.({ data: { type: "ready", hasOffscreenCanvas: opts.hasOffscreenCanvas ?? true } });
    }
  });
  return { worker: worker as unknown as Worker, terminated, messages };
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("createBarcodeDecoderPool", () => {
  test("reuses one warm worker across sessions and decodes frames", async () => {
    const sample: DetectedBarcode = {
      rawValue: "BOX-128",
      format: "Code128",
      boundingBox: { x: 10, y: 20, width: 100, height: 30 },
      cornerPoints: [
        { x: 10, y: 20 },
        { x: 110, y: 20 },
        { x: 110, y: 50 },
        { x: 10, y: 50 },
      ],
    };
    let created = 0;
    const close = vi.fn();
    vi.stubGlobal("createImageBitmap", async () => ({ close }));

    const pool = createBarcodeDecoderPool(() => {
      created++;
      return makeFakeWorker({
        onDetect: (msg, reply) => reply({ type: "result", id: msg.id, barcodes: [sample] }),
      }).worker;
    });

    const first = pool.acquire();
    expect(await first.decode(video)).toEqual([sample]);
    first.dispose();

    const second = pool.acquire();
    expect(await second.decode(video)).toEqual([sample]);
    expect(created).toBe(1);
    pool.shutdown();
  });

  test("falls back to canvas ImageData capture when OffscreenCanvas is absent or createImageBitmap throws", async () => {
    const seen: unknown[] = [];
    const pool = createBarcodeDecoderPool(
      () =>
        makeFakeWorker({
          hasOffscreenCanvas: false,
          onDetect: (msg, reply) => {
            seen.push(msg);
            reply({ type: "result", id: msg.id, barcodes: [] });
          },
        }).worker,
      { captureImageData: () => fakeImageData() }
    );

    const decoder = pool.acquire();
    expect(await decoder.decode(video)).toEqual([]);
    expect(seen).toHaveLength(1);
    expect((seen[0] as { imageData?: ImageData }).imageData).toBeDefined();
    pool.shutdown();

    // Also falls back if createImageBitmap rejects at runtime.
    const seenFallback: unknown[] = [];
    vi.stubGlobal("createImageBitmap", async () => {
      throw new Error("createImageBitmap unsupported");
    });
    const pool2 = createBarcodeDecoderPool(
      () =>
        makeFakeWorker({
          hasOffscreenCanvas: true,
          onDetect: (msg, reply) => {
            seenFallback.push(msg);
            reply({ type: "result", id: msg.id, barcodes: [] });
          },
        }).worker,
      { captureImageData: () => fakeImageData() }
    );
    expect(await pool2.acquire().decode(video)).toEqual([]);
    expect((seenFallback[0] as { imageData?: ImageData }).imageData).toBeDefined();
    pool2.shutdown();
  });

  test("recovers from transient worker failures and escalates a fatal error after MAX_RECOVERIES", async () => {
    vi.stubGlobal("createImageBitmap", async () => ({ close: vi.fn() }));
    let count = 0;
    const pool = createBarcodeDecoderPool(
      () => {
        count++;
        return makeFakeWorker({
          onDetect: (msg, reply) => reply({ type: "result", id: msg.id, barcodes: [], error: `boom ${count}` }),
        }).worker;
      },
      { maxRecoveries: 2 }
    );

    const decoder = pool.acquire();
    await expect(decoder.decode(video)).rejects.toThrow("boom 1");
    await expect(decoder.decode(video)).rejects.toThrow("boom 2");
    await expect(decoder.decode(video)).rejects.toBeInstanceOf(BarcodeDecoderFatalError);
    expect(count).toBe(3);
    pool.shutdown();
  });

  test("discards a failed startup so a subsequent retry succeeds", async () => {
    vi.stubGlobal("createImageBitmap", async () => ({ close: vi.fn() }));
    let attempt = 0;
    const pool = createBarcodeDecoderPool(() => {
      attempt++;
      if (attempt === 1) return makeFakeWorker({ failInit: "wasm blocked" }).worker;
      return makeFakeWorker({
        onDetect: (msg, reply) => reply({ type: "result", id: msg.id, barcodes: [] }),
      }).worker;
    });

    await expect(pool.acquire().ready()).rejects.toBeInstanceOf(BarcodeDecoderFatalError);
    const retry = pool.acquire();
    await expect(retry.decode(video)).resolves.toEqual([]);
    expect(attempt).toBe(2);
    pool.shutdown();
  });

  test("worker-owned frame timeout replaces a hung worker even after the first session detaches", async () => {
    vi.useFakeTimers();
    vi.stubGlobal("createImageBitmap", async () => ({ close: vi.fn() }));
    let attempt = 0;
    const terminated: ReturnType<typeof vi.fn>[] = [];
    const pool = createBarcodeDecoderPool(
      () => {
        attempt++;
        const fake = makeFakeWorker({
          onDetect: (msg, reply) => {
            if (attempt === 1) return; // Never answers -> hangs.
            reply({ type: "result", id: msg.id, barcodes: [] });
          },
        });
        terminated.push(fake.terminated);
        return fake.worker;
      },
      { frameTimeoutMs: 500 }
    );

    const first = pool.acquire();
    const hung = first.decode(video);
    await vi.advanceTimersByTimeAsync(10);
    // Detach the first session while the frame is hung.
    first.dispose();

    // Advance past the worker slot's frame timeout: the hung worker must be killed.
    await vi.advanceTimersByTimeAsync(600);
    await expect(hung).resolves.toEqual([]);
    expect(terminated[0]).toHaveBeenCalledTimes(1);

    // Next session gets a fresh worker and succeeds.
    const second = pool.acquire();
    await expect(second.decode(video)).resolves.toEqual([]);
    expect(attempt).toBe(2);
    pool.shutdown();
  });

  test("serializes concurrent decode calls from multiple acquired handles without contention errors", async () => {
    vi.stubGlobal("createImageBitmap", async () => ({ close: vi.fn() }));
    let inFlight = 0;
    let maxInFlight = 0;
    const pool = createBarcodeDecoderPool(
      () =>
        makeFakeWorker({
          onDetect: (msg, reply) => {
            inFlight++;
            maxInFlight = Math.max(maxInFlight, inFlight);
            setTimeout(() => {
              inFlight--;
              reply({ type: "result", id: msg.id, barcodes: [] });
            }, 5);
          },
        }).worker
    );

    const a = pool.acquire();
    const b = pool.acquire();
    for (let i = 0; i < 4; i++) {
      await expect(Promise.all([a.decode(video), b.decode(video)])).resolves.toEqual([[], []]);
    }
    expect(maxInFlight).toBe(1);
    pool.shutdown();
  });
});

/** Renders a barcode with zxing-wasm/writer into padded RGBA ImageData and decodes it with our reader options. */
async function roundTrip(format: WriteInputBarcodeFormat, text: string, rotate90 = false) {
  const written = await writeBarcode(text, {
    format,
    scale: 3,
    addQuietZones: true,
    withHRT: false,
  });
  expect(written.error, `write ${format} (${text}) failed: ${written.error}`).toBeFalsy();
  const { data, width, height } = written.symbol!;
  const pad = 24;
  const w = (rotate90 ? height : width) + pad * 2;
  const h = (rotate90 ? width : height) + pad * 2;
  const rgba = new Uint8ClampedArray(w * h * 4).fill(255);
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const v = data[y * width + x]!;
      const dx = rotate90 ? height - 1 - y : x;
      const dy = rotate90 ? x : y;
      const offset = ((dy + pad) * w + (dx + pad)) * 4;
      rgba[offset] = v;
      rgba[offset + 1] = v;
      rgba[offset + 2] = v;
      rgba[offset + 3] = 255;
    }
  }
  const imageData = { data: rgba, width: w, height: h, colorSpace: "srgb" } as ImageData;
  const raw = await readBarcodes(imageData, DEFAULT_READER_OPTIONS);
  return mapReadResults(raw);
}

describe("zxing-wasm unified reader round-trip", () => {
  test.each([
    ["Code128", "BOX-128-ABC", "Code128", "BOX-128-ABC"],
    ["Code39", "000-042", "Code39", "000-042"],
    ["Code93", "BIN-93", "Code93", "BIN-93"],
    ["Codabar", "A12345B", "Codabar", "A12345B"],
    ["ITF", "12345678", "ITF", "12345678"],
    ["EAN13", "4006381333931", "EAN13", "4006381333931"],
    ["EAN8", "96385074", "EAN8", "96385074"],
    ["UPCA", "042100005264", "UPCA", "042100005264"],
    ["UPCE", "04252614", "UPCE", "0042100005264"],
    ["QRCode", "https://home.example/item/abc", "QRCode", "https://home.example/item/abc"],
    ["MicroQRCode", "BOX42", "MicroQRCode", "BOX42"],
    ["DataMatrix", "DM-BOX-99", "DataMatrix", "DM-BOX-99"],
    ["Aztec", "AZTEC-BOX-7", "Aztec", "AZTEC-BOX-7"],
    ["PDF417", "PDF417-LABEL-01", "PDF417", "PDF417-LABEL-01"],
    ["DataBar", "0123456789012", "DataBarOmni", "0101234567890128"],
  ] as const)("decodes %s (%s)", async (writeFmt, input, expectedFormat, expectedText) => {
    const results = await roundTrip(writeFmt, input);
    expect(results).toHaveLength(1);
    expect(results[0]!.format).toBe(expectedFormat);
    expect(results[0]!.rawValue).toBe(expectedText);
  });

  test("decodes a 90-degree rotated Code 128 barcode", async () => {
    const results = await roundTrip("Code128", "VERTICAL-BOX-128", true);
    expect(results).toHaveLength(1);
    expect(results[0]!.format).toBe("Code128");
    expect(results[0]!.rawValue).toBe("VERTICAL-BOX-128");
  });

  test("preserves raw control characters and GS1 payloads with textMode Plain", async () => {
    const withGs = await roundTrip("Code128", "AB\x1dCD");
    expect(withGs[0]!.rawValue).toBe("AB\x1dCD");
    // DataBar is GS1: Plain returns unparenthesized digits rather than HRI "(01)...".
    const gs1 = await roundTrip("DataBar", "0123456789012");
    expect(gs1[0]!.rawValue).toBe("0101234567890128");
    expect(gs1[0]!.rawValue).not.toContain("(");
  });

  test("real zxing-wasm UPC-E output parses through parseProductBarcode", async () => {
    const results = await roundTrip("UPCE", "04252614");
    expect(results).toHaveLength(1);
    expect(parseProductBarcode(results[0]!.rawValue, results[0]!.format)).toEqual({
      raw: "0042100005264",
      code: "042100005264",
      symbology: "UPC-E",
    });
  });
});
