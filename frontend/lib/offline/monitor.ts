import { initialState, reduce, statusOf, type ConnectivityEvent, type ConnectivityStatus } from "./connectivity";

export const ONLINE_INTERVAL_MS = 60_000;
export const OFFLINE_INTERVAL_MS = 15_000;
export const CONFIRM_DELAY_MS = 1500;
/** A refusal older than this is worth checking again before a write is turned away. */
export const STALE_PROBE_MS = 10_000;

export type MonitorOptions = {
  probe: () => Promise<boolean>;
  browserOnline: () => boolean;
  /** False while the app is in the background, where probing only drains the battery. */
  visible: () => boolean;
  /** Start out assuming the server is unreachable, as it was before a reload. */
  startUnreachable?: boolean;
  onChange: (status: ConnectivityStatus, previous: ConnectivityStatus) => void;
  now?: () => number;
};

export type ConnectivityMonitor = ReturnType<typeof createMonitor>;

export function createMonitor(options: MonitorOptions) {
  const now = options.now ?? Date.now;
  let state = initialState(options.browserOnline(), !options.startUnreachable);
  let timer: ReturnType<typeof setTimeout> | null = null;
  let running: Promise<ConnectivityStatus> | null = null;
  let lastProbe = 0;
  let uploads = 0;

  function status(): ConnectivityStatus {
    return statusOf(state);
  }

  function apply(event: ConnectivityEvent) {
    const previous = status();
    state = reduce(state, event);
    const next = status();
    if (next !== previous) {
      options.onChange(next, previous);
    }
  }

  function schedule(delay?: number) {
    if (timer !== null) clearTimeout(timer);
    timer = null;
    if (!options.visible()) return;
    timer = setTimeout(
      () => {
        void check();
      },
      delay ?? (status() === "online" ? ONLINE_INTERVAL_MS : OFFLINE_INTERVAL_MS)
    );
  }

  /** Ask the server whether it is there. Concurrent callers share one request. */
  function check(): Promise<ConnectivityStatus> {
    running ??= (async () => {
      const ok = await options.probe();
      lastProbe = now();
      let delay: number | undefined;
      if (ok) {
        apply("probe-ok");
      } else if (uploads === 0) {
        // A large upload can fill a phone's uplink and starve the probe, so its
        // failures say nothing while one is running.
        apply("probe-fail");
        if (state.reachable) delay = CONFIRM_DELAY_MS;
      }
      running = null;
      schedule(delay);
      return status();
    })();
    return running;
  }

  return {
    status,
    check,
    /** A real answer to an ordinary request. */
    reportSuccess() {
      if (status() === "online" && state.failures === 0) return;
      apply("probe-ok");
      schedule();
    },
    /** A request failed, or was answered from the cache. */
    reportFailure() {
      void check();
    },
    browserChanged(online: boolean) {
      apply(online ? "browser-online" : "browser-offline");
      if (online) void check();
      else schedule();
    },
    visibilityChanged() {
      if (options.visible()) void check();
      else if (timer !== null) {
        clearTimeout(timer);
        timer = null;
      }
    },
    /**
     * Whether a write should be refused right now. It never waits for the server:
     * a write made while read-only must not happen a moment later.
     */
    writesBlocked(): boolean {
      const blocked = status() !== "online";
      // Look again, so that the next attempt may go through.
      if (status() === "unreachable" && now() - lastProbe > STALE_PROBE_MS) void check();
      return blocked;
    },
    uploadStarted() {
      uploads += 1;
    },
    uploadFinished() {
      uploads = Math.max(0, uploads - 1);
    },
    start() {
      void check();
    },
    stop() {
      if (timer !== null) clearTimeout(timer);
      timer = null;
    },
  };
}
