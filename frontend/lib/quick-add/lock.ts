/** How long a tab's claim is honoured; longer than a create request can take. */
const CLAIM_LIFETIME_MS = 90_000;
/** How long another tab's write gets to show up before a claim counts as won. */
const SETTLE_MS = 100;
/** A write takes no time, so a tab that closed during one must not hold the others up. */
const WRITE_CLAIM_LIFETIME_MS = 10_000;
const WRITE_TIMEOUT_MS = 15_000;

/**
 * Runs `task` while no other tab runs one of the same name, telling it whether it got
 * that turn. Web Locks need a secure context, so a plain-HTTP server falls back to a
 * claim in localStorage: write it, wait, and go ahead only if it is still ours. Tabs
 * that both found it free then agree on the one that wrote last.
 */
export async function exclusively<T>(
  name: string,
  task: (granted: boolean) => Promise<T>,
  claimLifetimeMs = CLAIM_LIFETIME_MS
): Promise<T> {
  const locks = globalThis.navigator?.locks;
  if (locks) return (await locks.request(name, { ifAvailable: true }, lock => task(lock !== null))) as T;

  const key = `${name}/claim`;
  const id = `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
  const holder = (): { id: string; until: number } | null => {
    try {
      return JSON.parse(localStorage.getItem(key) ?? "null");
    } catch {
      return null;
    }
  };

  if ((holder()?.until ?? 0) > Date.now()) return task(false);
  try {
    localStorage.setItem(key, JSON.stringify({ id, until: Date.now() + claimLifetimeMs }));
  } catch {
    // Nothing can be stored, so there is nothing to share with another tab either.
    return task(true);
  }
  await new Promise(resolve => setTimeout(resolve, SETTLE_MS));
  if (holder()?.id !== id) return task(false);

  try {
    return await task(true);
  } finally {
    if (holder()?.id === id) localStorage.removeItem(key);
  }
}

/** Like `exclusively`, but waits for the turn. Rejects if it has not come in `timeoutMs`. */
export async function inTurn<T>(
  name: string,
  task: () => Promise<T>,
  timeoutMs: number,
  claimLifetimeMs?: number
): Promise<T> {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    const turn = await exclusively(name, async granted => (granted ? { result: await task() } : null), claimLifetimeMs);
    if (turn) return turn.result;
    if (Date.now() >= deadline) throw new Error("timed out waiting for another tab");
    await new Promise(resolve => setTimeout(resolve, SETTLE_MS));
  }
}

/**
 * Runs `write` when no other tab is running one of the same name, in the order asked.
 * If a turn never comes it runs anyway, so that a change is never lost.
 */
export async function serialized(name: string, write: () => void): Promise<void> {
  const locks = globalThis.navigator?.locks;
  if (locks) {
    await locks.request(name, async () => write());
    return;
  }

  let ran = false;
  const once = async () => {
    ran = true;
    write();
  };
  try {
    await inTurn(name, once, WRITE_TIMEOUT_MS, WRITE_CLAIM_LIFETIME_MS);
  } catch (error) {
    if (ran) throw error;
    write();
  }
}
