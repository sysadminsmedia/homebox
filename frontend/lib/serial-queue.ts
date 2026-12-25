/** Runs async tasks one after another, in the order they were queued. */
export function createSerialQueue() {
  let tail: Promise<unknown> = Promise.resolve();

  return {
    run<T>(task: () => Promise<T>): Promise<T> {
      const result = tail.then(task);
      tail = result.catch(() => {});
      return result;
    },
    /** Resolves once the queue is empty, including tasks queued while waiting. */
    async idle(): Promise<void> {
      let awaited;
      do {
        awaited = tail;
        await awaited;
      } while (awaited !== tail);
    },
  };
}

/**
 * Writes to entries that a later read must not overtake. The edit forms save the whole entry, so they
 * wait for this to be idle before loading one.
 */
export const itemWrites = createSerialQueue();
