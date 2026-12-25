import { afterEach, describe, expect, test, vi } from "vitest";
import { withFallback } from "./decoder";
import { startWorkerDecoder } from "./worker-decoder";

const video = {} as HTMLVideoElement;

/** A worker that answers every frame with `result`. */
function fakeWorker(result: object) {
  const worker = {
    onmessage: null as ((event: { data: object }) => void) | null,
    onerror: null,
    terminate: vi.fn(),
    postMessage(message: { type: string }) {
      const reply = message.type === "configure" ? { type: "configured" } : { type: "result", ...result };
      queueMicrotask(() => worker.onmessage?.({ data: reply }));
    },
  };
  queueMicrotask(() => worker.onmessage?.({ data: { type: "ready" } }));
  return worker as unknown as Worker;
}

async function decoderFor(result: object) {
  vi.stubGlobal("createImageBitmap", async () => ({}));
  return await startWorkerDecoder(fakeWorker(result), ["qr_code"]);
}

afterEach(() => vi.unstubAllGlobals());

describe("startWorkerDecoder", () => {
  test("an empty frame is not a failure", async () => {
    const decoder = await decoderFor({ barcodes: [] });
    const fallback = vi.fn();
    const wrapped = withFallback(decoder, fallback);
    for (let i = 0; i < 5; i++) expect(await wrapped.decode(video)).toEqual([]);
    expect(fallback).not.toHaveBeenCalled();
  });

  test("detection that keeps throwing hands over to the fallback", async () => {
    const decoder = await decoderFor({ barcodes: [], error: "RuntimeError: unreachable" });
    const wrapped = withFallback(decoder, () => ({ decode: async () => ["ok"], interval: 1, dispose: () => {} }));
    for (let i = 0; i < 3; i++) await expect(wrapped.decode(video)).rejects.toThrow("unreachable");
    expect(await wrapped.decode(video)).toEqual(["ok"]);
  });
});
