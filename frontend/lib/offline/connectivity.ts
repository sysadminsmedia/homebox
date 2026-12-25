/**
 * Whether HomeBox can be reached, as opposed to whether the device merely has a
 * network. Pure, so it can be tested without a browser.
 */
export type ConnectivityStatus = "online" | "offline" | "unreachable";

export type ConnectivityState = {
  /** What navigator.onLine says. */
  browserOnline: boolean;
  /** Whether the server answered recently. Assumed true until shown otherwise. */
  reachable: boolean;
  failures: number;
};

export type ConnectivityEvent = "browser-online" | "browser-offline" | "probe-ok" | "probe-fail";

/** Probe failures in a row before the server counts as unreachable. A phone's radio is often slow to wake. */
export const FAILURE_THRESHOLD = 2;

export function initialState(browserOnline = true, reachable = true): ConnectivityState {
  return { browserOnline, reachable, failures: reachable ? 0 : FAILURE_THRESHOLD };
}

export function reduce(state: ConnectivityState, event: ConnectivityEvent): ConnectivityState {
  switch (event) {
    case "browser-offline":
      return { ...state, browserOnline: false };
    case "browser-online":
      return { ...state, browserOnline: true };
    case "probe-ok":
      // An answer from the server is better evidence than navigator.onLine.
      return { browserOnline: true, reachable: true, failures: 0 };
    case "probe-fail": {
      const failures = Math.min(state.failures + 1, FAILURE_THRESHOLD);
      return { ...state, failures, reachable: failures < FAILURE_THRESHOLD && state.reachable };
    }
  }
}

export function statusOf(state: ConnectivityState): ConnectivityStatus {
  if (!state.browserOnline) return "offline";
  return state.reachable ? "online" : "unreachable";
}

export const PROBE_TIMEOUT_MS = 5000;

/** One health check. Only HomeBox's own JSON counts, so a captive portal's page does not. */
export async function probeServer(
  fetcher: typeof fetch,
  url: string,
  timeoutMs: number = PROBE_TIMEOUT_MS
): Promise<boolean> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    const response = await fetcher(url, { cache: "no-store", signal: controller.signal });
    if (!response.ok) return false;
    const body = (await response.json()) as { health?: unknown };
    return typeof body?.health === "boolean";
  } catch {
    return false;
  } finally {
    clearTimeout(timer);
  }
}
