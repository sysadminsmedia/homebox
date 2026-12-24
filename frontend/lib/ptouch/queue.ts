/** Prints a queue one tape width at a time, asking for each cassette change. */
import type { QueueEntry, WidthGroup } from "../label-queue";
import { PtouchError } from "./driver";

export interface QueueRun {
  /** A snapshot; later queue edits do not affect the run. */
  groups: WidthGroup[];
  /** One printer job; `labels` holds one element per copy. */
  print(
    tapeMm: number,
    labels: QueueEntry[],
    onProgress: (printed: number) => void
  ): Promise<{ printed: number; cancelled: boolean }>;
  /** Resolves false to stop. `loadedMm` is set when the printer reported another tape. */
  confirmSwap(tapeMm: number, loadedMm?: number): Promise<boolean>;
  /** Once for each label the printer confirmed. */
  confirmed(entryId: string): void;
  /** Aborting ends the run without another prompt or job. */
  signal?: AbortSignal;
}

export async function runQueue(run: QueueRun): Promise<"done" | "stopped"> {
  const pending = [...run.groups];
  let first = true;
  let ask = false;
  let found: number | undefined;

  while (pending.length) {
    const group = pending[0]!;
    if (run.signal?.aborted) return "stopped";
    if (ask && !(await run.confirmSwap(group.tapeMm, found))) return "stopped";
    if (run.signal?.aborted) return "stopped";

    const labels = group.entries.flatMap(entry => Array<QueueEntry>(entry.copies).fill(entry));
    let reported = 0;
    try {
      const result = await run.print(group.tapeMm, labels, printed => {
        while (reported < printed) run.confirmed(labels[reported++]!.id);
      });
      if (result.cancelled) return "stopped";
    } catch (error) {
      // A mismatch found on connecting: nothing was sent.
      const mismatch =
        error instanceof PtouchError &&
        error.kind === "wrong_tape" &&
        error.printed === 0 &&
        error.loadedMm !== undefined;
      if (!mismatch) throw error;
      if (run.signal?.aborted) return "stopped";
      const loaded = pending.findIndex(g => g.tapeMm === error.loadedMm);
      if (first && loaded > 0) {
        // Start with what is already in the printer.
        pending.unshift(...pending.splice(loaded, 1));
        ask = false;
      } else {
        ask = true;
        found = error.loadedMm;
      }
      first = false;
      continue;
    }

    pending.shift();
    first = false;
    ask = true;
    found = undefined;
  }
  return "done";
}
