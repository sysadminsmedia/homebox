/**
 * Keeps a slow response from overwriting a newer one. Call the guard when a
 * request starts and the function it returns when the response is about to be
 * applied: false means a request made later has already been applied. A later
 * request that fails never claims, so the earlier answer still lands.
 */
export function createLatestGuard() {
  let started = 0;
  let applied = 0;

  return () => {
    const mine = ++started;
    return () => {
      if (mine < applied) {
        return false;
      }
      applied = mine;
      return true;
    };
  };
}
