import type { BarcodeFormat } from "barcode-detector";
import type { WorkerResponse } from "../../workers/barcode-detector";
import type { Decoder } from "./decoder";

/** The worker's WASM comes from a CDN; offline it may never answer. */
const START_TIMEOUT = 4000;
/** A frame the worker has not answered by now never will be. */
const FRAME_TIMEOUT = 4000;
/** Minimum time between frames sent to the worker. */
const INTERVAL = 100;

interface Pending {
  done: (values: string[]) => void;
  fail: (reason: unknown) => void;
}

/** Decodes frames in a barcode worker that has just been created. */
export function startWorkerDecoder(worker: Worker, formats: BarcodeFormat[]): Promise<Decoder> {
  return new Promise((resolve, reject) => {
    let pending: Pending | null = null;
    let broken: unknown = null;
    let id = 0;

    // Before the worker is ready this rejects the start, afterwards the frames.
    const fail = (reason: unknown) => {
      clearTimeout(timer);
      worker.terminate();
      broken = reason;
      pending?.fail(reason);
      pending = null;
      reject(reason);
    };
    const timer = setTimeout(() => fail(new Error("barcode worker timed out")), START_TIMEOUT);

    const decoder: Decoder = {
      interval: INTERVAL,
      async decode(video) {
        if (broken) throw broken;
        const frame = await createImageBitmap(video);
        return new Promise<string[]>((done, failFrame) => {
          const frameTimer = setTimeout(() => fail(new Error("barcode worker stopped answering")), FRAME_TIMEOUT);
          pending = {
            done: values => {
              clearTimeout(frameTimer);
              done(values);
            },
            fail: reason => {
              clearTimeout(frameTimer);
              failFrame(reason);
            },
          };
          worker.postMessage({ type: "detect", frame, id: ++id }, [frame]);
        });
      },
      dispose() {
        worker.terminate();
        pending?.done([]);
        pending = null;
      },
    };

    worker.onerror = fail;
    worker.onmessage = (event: MessageEvent<WorkerResponse>) => {
      const msg = event.data;
      if (msg.type === "ready") {
        worker.postMessage({ type: "configure", formats });
      } else if (msg.type === "configured") {
        clearTimeout(timer);
        resolve(decoder);
      } else if (msg.type === "error") {
        fail(new Error(msg.message));
      } else if (msg.type === "result") {
        if (msg.error) pending?.fail(new Error(msg.error));
        else pending?.done(msg.barcodes.map(b => b.rawValue));
        pending = null;
      }
    };
  });
}
