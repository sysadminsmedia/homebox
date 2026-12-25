/** Runs async tasks one after another, in the order they were queued. */
export function createSerialQueue() {
  let tail: Promise<unknown> = Promise.resolve();

  return {
    run<T>(task: () => Promise<T>): Promise<T> {
      const result = tail.then(task);
      tail = result.catch(() => {});
      return result;
    },
    /** Resolves once everything queued so far has finished. */
    async idle(): Promise<void> {
      await tail;
    },
  };
}
