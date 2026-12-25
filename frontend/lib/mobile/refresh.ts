/**
 * Reloads one piece of a page. It assigns new data only on success, keeps what is
 * on screen otherwise, and throws to report the failure.
 */
export type RefreshHandler = () => Promise<unknown>;

export function createRefreshRegistry() {
  const handlers = new Set<RefreshHandler>();

  return {
    register(handler: RefreshHandler) {
      handlers.add(handler);
      return () => {
        handlers.delete(handler);
      };
    },
    /** Runs every handler; false if any of them failed. */
    async run(): Promise<boolean> {
      const results = await Promise.allSettled([...handlers].map(async handler => handler()));
      return results.every(result => result.status === "fulfilled");
    },
  };
}

/**
 * A RefreshHandler for data held in a ref. `key` names what is being loaded. A
 * response is dropped if the key changed meanwhile, or if `dispose` was called:
 * the request outlives its page, whose ref may by then be shared with another.
 * It is also dropped if the data was replaced while it loaded, say by the reload
 * after an edit, which a slower answer from before the edit must not undo.
 * `settled` resolves once the page's own load of this data is idle: one already
 * on its way would otherwise land afterwards and put older data back.
 */
export function createDataRefresh<T>(
  target: { value: T },
  load: () => Promise<T>,
  key: () => unknown = () => null,
  settled: () => Promise<unknown> = async () => {}
) {
  let disposed = false;

  return {
    async handler() {
      const before = key();
      await settled();
      const shown = target.value;
      const value = await load();
      if (!disposed && key() === before && target.value === shown) {
        target.value = value;
      }
    },
    dispose() {
      disposed = true;
    },
  };
}
