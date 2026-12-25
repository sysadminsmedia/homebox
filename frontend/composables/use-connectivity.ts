import { computed, ref } from "vue";
import type { ConnectivityStatus } from "../lib/offline/connectivity";
import type { ConnectivityMonitor } from "../lib/offline/monitor";
import { createStaleTracker } from "../lib/offline/stale";
import { clearInventoryCaches } from "../lib/offline/cache";

const OWNER_KEY = "hb.offline.owner";

const status = ref<ConnectivityStatus>("online");
const reconnectListeners = new Set<() => void>();
let monitor: ConnectivityMonitor | null = null;

export const staleData = createStaleTracker();

const SESSION_KEY = "hb.offline.session";
let localSession = "";

/*
 * Which sign-in is current. It lives in storage because tabs share the cookies
 * and the cache: one tab signing in or out ends the session in all of them.
 */
export function offlineSession(): string {
  try {
    return localStorage.getItem(SESSION_KEY) ?? localSession;
  } catch {
    return localSession;
  }
}

function newSession() {
  // Unique rather than counted, so that two tabs cannot arrive at the same one.
  localSession = `${Date.now()}-${Math.random()}`;
  try {
    localStorage.setItem(SESSION_KEY, localSession);
  } catch {
    // Without storage only this tab can tell.
  }
}

/** The account the cached data belongs to. */
export const cacheOwner = {
  get(): string | null {
    try {
      return localStorage.getItem(OWNER_KEY);
    } catch {
      return null;
    }
  },
  set(id: string | null) {
    try {
      if (id) localStorage.setItem(OWNER_KEY, id);
      else localStorage.removeItem(OWNER_KEY);
    } catch {
      // Storage can be unavailable; the owner is then simply not remembered.
    }
  },
};

/** Someone signed in: who has to be identified before cached data is shown. */
export function startOfflineSession() {
  newSession();
  staleData.clear();
  cacheOwner.set(null);
}

/** Forget everything cached for this session: on sign-out and when it expires. */
export async function endOfflineSession() {
  newSession();
  staleData.clear();
  cacheOwner.set(null);
  await clearInventoryCaches();
}

export function connectMonitor(next: ConnectivityMonitor) {
  monitor = next;
  status.value = next.status();
}

export function publishStatus(next: ConnectivityStatus, previous: ConnectivityStatus) {
  status.value = next;
  if (next === "online" && previous !== "online") {
    reconnectListeners.forEach(listener => listener());
  }
}

/** Calls back each time the server comes back. Returns the way to stop. */
export function onReconnect(listener: () => void): () => void {
  reconnectListeners.add(listener);
  return () => reconnectListeners.delete(listener);
}

export function useConnectivity() {
  return {
    status,
    /** HomeBox cannot be changed right now. */
    readOnly: computed(() => status.value !== "online"),
    retry: async () => (await monitor?.check()) ?? status.value,
  };
}
