import { describe, expect, it, vi } from "vitest";

import type { QueueEntry, WidthGroup } from "../label-queue";
import { PtouchError } from "./driver";
import { runQueue, type QueueRun } from "./queue";

const entry = (id: string, copies = 1): QueueEntry => ({
  id,
  templateId: `template-${id}`,
  kind: "item",
  entityId: id,
  name: id,
  copies,
});

const group = (tapeMm: number, ...entries: QueueEntry[]): WidthGroup => ({
  tapeMm,
  entries,
  labels: entries.reduce((sum, e) => sum + e.copies, 0),
});

const narrow = group(12, entry("a", 2), entry("b"));
const wide = group(24, entry("c"));

/** A printer with one cassette, which `confirmSwap` can change. */
function fake(loadedMm: number, options: { swapTo?: number[]; failAfter?: number; cancelAfter?: number } = {}) {
  const log: string[] = [];
  const swaps = [...(options.swapTo ?? [])];
  const state = { loadedMm };
  const confirmed: string[] = [];
  const run: QueueRun = {
    groups: [narrow, wide],
    async print(tapeMm, labels, onProgress, onConnected) {
      if (tapeMm !== state.loadedMm) {
        log.push(`refused ${tapeMm}`);
        const error = new PtouchError("wrong_tape", "The wrong tape is loaded");
        error.loadedMm = state.loadedMm;
        throw error;
      }
      onConnected();
      log.push(`print ${tapeMm}: ${labels.map(l => l.id).join(",")}`);
      for (let printed = 1; printed <= labels.length; printed++) {
        onProgress(printed);
        if (printed === options.failAfter) {
          const error = new PtouchError("printer", "Cover open");
          error.printed = printed;
          throw error;
        }
        if (printed === options.cancelAfter) return { printed, cancelled: true };
      }
      return { printed: labels.length, cancelled: false };
    },
    async confirmSwap(tapeMm, problem) {
      const found = problem?.loadedMm ?? problem?.kind;
      log.push(found === undefined ? `confirm ${tapeMm}` : `confirm ${tapeMm}, found ${found}`);
      const next = swaps.shift();
      if (next === undefined) return false;
      state.loadedMm = next;
      return true;
    },
    confirmed: id => confirmed.push(id),
  };
  return { run, log, confirmed };
}

describe("runQueue", () => {
  it("prints each width as one batch", async () => {
    const { run, log, confirmed } = fake(12, { swapTo: [24] });
    await expect(runQueue(run)).resolves.toBe("done");
    expect(log).toEqual(["print 12: a,a,b", "confirm 24", "print 24: c"]);
    expect(confirmed).toEqual(["a", "a", "b", "c"]);
  });

  it("starts with the loaded width", async () => {
    const { run, log } = fake(24, { swapTo: [12] });
    await runQueue(run);
    expect(log).toEqual(["refused 12", "print 24: c", "confirm 12", "print 12: a,a,b"]);
  });

  it("asks again while the wrong tape is loaded", async () => {
    const { run, log } = fake(0, { swapTo: [0, 12, 24] });
    await runQueue(run);
    expect(log).toEqual([
      "refused 12",
      "confirm 12, found 0",
      "refused 12",
      "confirm 12, found 0",
      "print 12: a,a,b",
      "confirm 24",
      "print 24: c",
    ]);
  });

  it("stops when the user declines", async () => {
    const { run, log, confirmed } = fake(12);
    await expect(runQueue(run)).resolves.toBe("stopped");
    expect(log).toEqual(["print 12: a,a,b", "confirm 24"]);
    expect(confirmed).toEqual(["a", "a", "b"]);
  });

  it("reports labels confirmed before a failure", async () => {
    const { run, confirmed } = fake(12, { failAfter: 2 });
    await expect(runQueue(run)).rejects.toThrow("Cover open");
    expect(confirmed).toEqual(["a", "a"]);
  });

  it("stops on cancel", async () => {
    const { run, log } = fake(12, { cancelAfter: 1, swapTo: [24] });
    await expect(runQueue(run)).resolves.toBe("stopped");
    expect(log).toEqual(["print 12: a,a,b"]);
  });

  it("does not treat a tape error after a label printed as a cassette to swap", async () => {
    const { run } = fake(12);
    const error = new PtouchError("wrong_tape", "Tape changed");
    error.printed = 1;
    error.loadedMm = 24;
    run.print = vi.fn().mockRejectedValue(error);
    await expect(runQueue(run)).rejects.toBe(error);
    expect(run.print).toHaveBeenCalledTimes(1);
  });

  it("does not ask for a swap after Cancel on the last label of a width", async () => {
    const { run, log } = fake(12, { swapTo: [24] });
    const abort = new AbortController();
    run.signal = abort.signal;
    run.confirmed = () => abort.abort(); // too late for the driver to stop this job
    await expect(runQueue(run)).resolves.toBe("stopped");
    expect(log).toEqual(["print 12: a,a,b"]);
  });

  it("does not ask for a swap when cancelled while connecting", async () => {
    const { run, log } = fake(0, { swapTo: [12] });
    const abort = new AbortController();
    run.signal = abort.signal;
    const print = run.print;
    run.print = (...args) => {
      abort.abort();
      return print(...args);
    };
    await expect(runQueue(run)).resolves.toBe("stopped");
    expect(log).toEqual(["refused 12"]);
  });

  it("prints nothing when already cancelled", async () => {
    const { run, log } = fake(12);
    run.signal = AbortSignal.abort();
    await expect(runQueue(run)).resolves.toBe("stopped");
    expect(log).toEqual([]);
  });

  /** The printer cannot be reached for the second job, as when its cover is still open. */
  function notReady(connects: boolean, at: number) {
    const printer = fake(12, { swapTo: [24, 24] });
    const print = printer.run.print;
    let calls = 0;
    printer.run.print = (tapeMm, labels, onProgress, onConnected) => {
      if (++calls !== at) return print(tapeMm, labels, onProgress, onConnected);
      if (connects) onConnected();
      return Promise.reject(new PtouchError(connects ? "unconfirmed" : "disconnected", "gone"));
    };
    return printer;
  }

  it("asks again when the printer is not ready after a swap", async () => {
    const { run, log } = notReady(false, 2);
    await expect(runQueue(run)).resolves.toBe("done");
    expect(log).toEqual(["print 12: a,a,b", "confirm 24", "confirm 24, found disconnected", "print 24: c"]);
  });

  it("does not offer to retry once the printer was connected", async () => {
    const { run, log } = notReady(true, 2);
    await expect(runQueue(run)).rejects.toThrow("gone");
    expect(log).toEqual(["print 12: a,a,b", "confirm 24"]);
  });

  it("fails at once when the printer cannot be reached to begin with", async () => {
    const { run, log } = notReady(false, 1);
    await expect(runQueue(run)).rejects.toThrow("gone");
    expect(log).toEqual([]);
  });
});
