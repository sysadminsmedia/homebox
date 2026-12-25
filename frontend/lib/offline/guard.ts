import type { RequestHooks } from "../requests/requests";
import type { ConnectivityMonitor } from "./monitor";
import type { StaleTracker } from "./stale";

/** POSTs that change nothing, so they need no warning. */
const READ_POSTS = /\/api\/v1\/(entities\/search\/image|label-templates\/[^/]+\/(preview|render[a-z-]*))(\?|$)/;
/** Signing in and recovering an account report their own errors. */
const PUBLIC_POSTS =
  /\/api\/v1\/users\/(login|register|forgot-password|reset-password|token-exchange)(\/|\?|$)|\/mcp\/oauth\//;
/** Local preferences are merged with the server's on their own. */
const SETTINGS = /\/api\/v1\/users\/self\/settings(\?|$)/;

export type GuardOptions = {
  monitor: ConnectivityMonitor;
  stale: StaleTracker;
  owner: { get(): string | null; set(id: string | null): void };
  /** Empties the inventory caches; false if that failed. */
  clearCaches: () => Promise<boolean>;
  /** Set for a while after the user asks to reload current data. */
  networkOnly: () => boolean;
  session?: () => string | number;
  /** The cache now belongs to a new account. */
  adopted?: () => void;
  notify: (kind: "read-only" | "stale" | "unreachable") => void;
};

/** How requests behave given what is known about the connection. */
export function createRequestHooks(options: GuardOptions): RequestHooks {
  const { monitor, stale, owner } = options;

  return {
    isExempt: url => READ_POSTS.test(url) || PUBLIC_POSTS.test(url),
    async refuseWrite(method, url) {
      if (await monitor.writesBlocked()) {
        options.notify("read-only");
        return true;
      }
      if (method !== "POST" && !SETTINGS.test(url) && stale.isStale(url)) {
        options.notify("stale");
        return true;
      }
      return false;
    },
    session: options.session,
    getHeaders() {
      const headers: Record<string, string> = {};
      const id = owner.get();
      if (id) headers["X-HB-Owner"] = id;
      // Offline wins: with no server to wait for, cached data beats none.
      if (monitor.status() !== "online") headers["X-HB-Offline"] = "1";
      else if (options.networkOnly()) headers["X-HB-Network-Only"] = "1";
      return headers;
    },
    uploadStarted: () => monitor.uploadStarted(),
    uploadFinished: () => monitor.uploadFinished(),
    networkError(method, url) {
      monitor.reportFailure();
      if (method !== "GET" && !READ_POSTS.test(url) && !SETTINGS.test(url)) {
        options.notify("unreachable");
      }
    },
    async response({ method, url, response, data, fromCache }) {
      if (fromCache) {
        monitor.reportFailure();
      } else if (response.status === 204 || response.headers.get("Content-Type")?.startsWith("application/json")) {
        monitor.reportSuccess();
      }

      if (method !== "GET" || !response.ok) return;
      stale.record(url, fromCache);

      // A different account than the cache was filled by: empty it first. This
      // also covers single sign-on, which never passes through the login form.
      if (!fromCache && /\/api\/v1\/users\/self(\?|$)/.test(url)) {
        const id = (data as { item?: { id?: string } } | null)?.item?.id;
        if (id && id !== owner.get()) {
          const session = options.session?.();
          const cleared = await options.clearCaches();
          // Signed out or in again meanwhile: this account is no longer the one.
          if (options.session?.() !== session) return;
          owner.set(cleared ? id : null);
          // What has been read so far was not filed under this account.
          if (cleared) options.adopted?.();
        }
      }
    },
  };
}
