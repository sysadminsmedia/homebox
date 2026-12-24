/** Prints a queue one tape width at a time, asking for each cassette change. */
import type { QueueEntry, WidthGroup } from "../label-queue";
import { PtouchError } from "./driver";

export interface QueueRun {
  /** A snapshot; later queue edits do not affect the run. */
  groups: WidthGroup[];
  /**
   * One printer job; `labels` holds one element per copy. `onConnected` is
   * called once the printer has answered, before the first label is sent.
   */
  print(
    tapeMm: number,
    labels: QueueEntry[],
    onProgress: (printed: number) => void,
    onConnected: () => void
  ): Promise<{ printed: number; cancelled: boolean }>;
  /** Resolves false to stop. `problem` is why the last attempt after a prompt did not start. */
  confirmSwap(tapeMm: number, problem?: PtouchError): Promise<boolean>;
  /** Once for each label the printer confirmed. */
  confirmed(entryId: string): void;
  /** Aborting ends the run without another prompt or job. */
  signal?: AbortSignal;
}

export async function runQueue(run: QueueRun): Promise<"done" | "stopped"> {
  const pending = [...run.groups];
  let first = true;
  let ask = false;
  let problem: PtouchError | undefined;

  while (pending.length) {
    const group = pending[0]!;
    if (run.signal?.aborted) return "stopped";
    const prompted = ask;
    if (prompted && !(await run.confirmSwap(group.tapeMm, problem))) return "stopped";
    if (run.signal?.aborted) return "stopped";

    const labels = group.entries.flatMap(entry => Array<QueueEntry>(entry.copies).fill(entry));
    let reported = 0;
    let connected = false;
    try {
      const result = await run.print(
        group.tapeMm,
        labels,
        printed => {
          while (reported < printed) run.confirmed(labels[reported++]!.id);
        },
        () => (connected = true)
      );
      if (result.cancelled) return "stopped";
    } catch (error) {
      if (!(error instanceof PtouchError)) throw error;
      // A mismatch found on connecting: nothing was sent.
      const mismatch = error.kind === "wrong_tape" && error.printed === 0 && error.loadedMm !== undefined;
      // Nothing was sent either if Continue came before the printer was ready.
      if (!mismatch && !(prompted && !connected)) throw error;
      if (run.signal?.aborted) return "stopped";
      const loaded = mismatch ? pending.findIndex(g => g.tapeMm === error.loadedMm) : -1;
      if (first && loaded > 0) {
        // Start with what is already in the printer.
        pending.unshift(...pending.splice(loaded, 1));
        ask = false;
      } else {
        ask = true;
        problem = error;
      }
      first = false;
      continue;
    }

    pending.shift();
    first = false;
    ask = true;
    problem = undefined;
  }
  return "done";
}
