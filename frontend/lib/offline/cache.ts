/**
 * The page's side of the offline cache. Every function is safe without
 * CacheStorage, which browsers only offer over HTTPS (or on localhost), and none
 * of them rejects: a broken cache must not break signing in or out.
 */
export const API_CACHE = "hb-api-v1";
export const IMAGE_CACHE = "hb-images-v1";
export const CONFIG_CACHE = "hb-offline-config";
/** The unpartitioned cache earlier builds filled. */
export const LEGACY_CACHE = "api-cache";
export const RETENTION_KEY = "/__hb-offline/retention-days";
export const RETENTION_OPTIONS = [1, 7, 30];
export const DEFAULT_RETENTION_DAYS = 7;

export function cacheStorage(): CacheStorage | undefined {
  try {
    return globalThis.caches;
  } catch {
    return undefined;
  }
}

export async function getCacheStats(storage = cacheStorage()): Promise<{ api: number; images: number } | null> {
  if (!storage) return null;
  try {
    const count = async (name: string) =>
      (await storage.has(name)) ? (await (await storage.open(name)).keys()).length : 0;
    return { api: await count(API_CACHE), images: await count(IMAGE_CACHE) };
  } catch {
    return null;
  }
}

const CLEARED_KEY = "hb.offline.cleared";
/** When the caches were last cleared. The worker keeps nothing requested before. */
export const CLEARED_AT = "/__hb-offline/cleared";

let localMark = "";

/** Changes each time the caches are cleared, in any tab. */
function clearedMark(): string {
  try {
    return globalThis.localStorage?.getItem(CLEARED_KEY) ?? localMark;
  } catch {
    return localMark;
  }
}

function markCleared() {
  localMark = `${Date.now()}-${Math.random()}`;
  try {
    globalThis.localStorage?.setItem(CLEARED_KEY, localMark);
  } catch {
    // Without storage only this tab can tell.
  }
}

/** Removes cached inventory data. The app itself, the session and preferences stay. */
export async function clearInventoryCaches(storage = cacheStorage()): Promise<boolean> {
  if (!storage) return true;
  // Running downloads ask for nothing more, and what is already on its way is
  // turned down by the worker.
  markCleared();
  try {
    const config = await storage.open(CONFIG_CACHE);
    await config.put(CLEARED_AT, new Response(String(Date.now())));
    await Promise.all([API_CACHE, IMAGE_CACHE, LEGACY_CACHE].map(name => storage.delete(name)));
    return true;
  } catch (e) {
    console.warn("failed to clear cached data", e);
    return false;
  }
}

export async function pruneCaches(days: number, storage = cacheStorage(), now = Date.now()): Promise<number> {
  if (!storage) return 0;
  let removed = 0;
  try {
    for (const name of [API_CACHE, IMAGE_CACHE]) {
      const cache = await storage.open(name);
      for (const request of await cache.keys()) {
        const date = Date.parse((await cache.match(request))?.headers.get("Date") ?? "");
        if (date && now - date > days * 86_400_000) {
          await cache.delete(request);
          removed += 1;
        }
      }
    }
  } catch (e) {
    console.warn("failed to prune cached data", e);
  }
  return removed;
}

const RETENTION_PREFERENCE = "hb.offline.retention-days";

/** A device setting, so deliberately not one of the synced preferences. */
export function loadRetention(): number {
  try {
    const days = Number(globalThis.localStorage?.getItem(RETENTION_PREFERENCE));
    return RETENTION_OPTIONS.includes(days) ? days : DEFAULT_RETENTION_DAYS;
  } catch {
    return DEFAULT_RETENTION_DAYS;
  }
}

export async function saveRetention(days: number, storage = cacheStorage()): Promise<void> {
  try {
    globalThis.localStorage?.setItem(RETENTION_PREFERENCE, String(days));
  } catch {
    // The worker's copy below still applies it.
  }
  await storeRetention(days, storage);
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let value = bytes / 1024;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${value.toFixed(1)} ${units[unit]}`;
}

/** Tells the service worker how old cached data may be. */
export async function storeRetention(days: number, storage = cacheStorage()): Promise<void> {
  if (!storage) return;
  try {
    const cache = await storage.open(CONFIG_CACHE);
    await cache.put(RETENTION_KEY, new Response(String(days)));
  } catch (e) {
    console.warn("failed to store the retention preference", e);
  }
}

export type RefreshResult = {
  refreshed: number;
  failed: number;
  removed: number;
  /** The caches were cleared before it was done. */
  cancelled?: boolean;
};

export type RefreshOptions = {
  /** `.../api/v1` */
  apiBase: string;
  owner: string | null;
  tenant: string | null;
  fetcher: typeof fetch;
  storage?: CacheStorage;
};

/** What browsing offline needs first, spelled the way the app asks for it. */
const CORE = [
  "/users/self",
  "/groups/all",
  "/groups",
  "/groups/statistics",
  "/tags",
  "/entity-types",
  "/entities/tree?withItems=false",
  "/entities?filterChildren=true&isLocation=true",
  "/entities?filterChildren=false&isLocation=true",
];

/**
 * Downloads everything already cached again, plus the basics. The requests pass
 * through the service worker, which stores the answers.
 */
export async function refreshCachedData(options: RefreshOptions): Promise<RefreshResult> {
  const storage = options.storage ?? cacheStorage();
  const result: RefreshResult = { refreshed: 0, failed: 0, removed: 0 };
  if (!storage) return result;
  const mark = clearedMark();
  const cleared = () => clearedMark() !== mark;

  type Job = { url: string; tenant: string | null; key?: Request };
  const jobs = new Map<string, Job>();
  for (const path of CORE) {
    const url = new URL(options.apiBase + path, globalThis.location?.origin ?? "http://localhost").href;
    jobs.set(`${options.tenant ?? ""} ${url}`, { url, tenant: options.tenant });
  }

  const cache = await storage.open(API_CACHE);
  for (const key of await cache.keys()) {
    const url = new URL(key.url);
    const tenant = url.searchParams.get("__tenant");
    url.searchParams.delete("__tenant");
    url.searchParams.delete("__owner");
    const account = /\/api\/v1\/(users\/self|groups\/all|currencies)/.test(url.pathname);
    jobs.set(`${account ? (options.tenant ?? "") : (tenant ?? "")} ${url.href}`, {
      url: url.href,
      tenant: account ? options.tenant : tenant,
      key,
    });
  }

  const queue = [...jobs.values()];
  const worker = async () => {
    for (let job = queue.shift(); job && !cleared(); job = queue.shift()) {
      const headers: Record<string, string> = { "X-HB-Network-Only": "1" };
      if (job.tenant) headers["X-Tenant"] = job.tenant;
      if (options.owner) headers["X-HB-Owner"] = options.owner;
      try {
        const response = await options.fetcher(job.url, { headers });
        if ((response.status === 403 || response.status === 404) && job.key) {
          await cache.delete(job.key);
          result.removed += 1;
        } else if (response.ok && !response.headers.get("X-HB-Cache")) {
          result.refreshed += 1;
        } else {
          result.failed += 1;
        }
      } catch {
        result.failed += 1;
      }
    }
  };
  await Promise.all([worker(), worker(), worker(), worker()]);
  if (cleared()) result.cancelled = true;
  return result;
}
