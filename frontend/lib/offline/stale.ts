/**
 * Remembers which data on screen came from the offline cache. Editing forms send
 * the whole record back, so saving over one of those would undo whatever changed
 * on the server since it was cached.
 *
 * A later answer from the server does not lift this: a form opened on the cached
 * values still holds them. Only leaving the page does, or reloading it.
 */
export function createStaleTracker() {
  // path -> query string -> its latest answer, and any since the page was opened
  const seen = new Map<string, Map<string, { latest: boolean; shown: boolean }>>();

  function split(url: string): [string, string] {
    const [path = "", query = ""] = url.replace(/^.*?\/api\/v1/, "").split("?");
    const params = new URLSearchParams(query);
    params.delete("access_token");
    return [path, params.toString()];
  }

  function cached(path: string): boolean | undefined {
    const variants = seen.get(path);
    if (!variants) return undefined;
    return [...variants.values()].some(answer => answer.shown);
  }

  return {
    record(url: string, fromCache: boolean) {
      const [path, query] = split(url);
      const variants = seen.get(path) ?? new Map<string, { latest: boolean; shown: boolean }>();
      variants.set(query, { latest: fromCache, shown: fromCache || !!variants.get(query)?.shown });
      seen.set(path, variants);
    },
    /** Whether a PUT, PATCH or DELETE of this URL would act on cached data. */
    isStale(url: string): boolean {
      const [path] = split(url);
      // Account actions do not write displayed records back.
      if (path.startsWith("/users/")) return false;

      // Maintenance entries are listed under their item but written by their own id.
      if (path.startsWith("/maintenance/")) {
        return [...seen.keys()].some(key => key.endsWith("/maintenance") && cached(key));
      }

      // The most specific thing we know about wins.
      const segments = path.split("/").filter(Boolean);
      while (segments.length > 0) {
        const found = cached("/" + segments.join("/"));
        if (found !== undefined) return found;
        segments.pop();
      }
      return false;
    },
    /** Another page was opened, so forms filled from older answers are gone. */
    leftPage() {
      for (const variants of seen.values()) {
        for (const answer of variants.values()) answer.shown = answer.latest;
      }
    },
    clear() {
      seen.clear();
    },
  };
}

export type StaleTracker = ReturnType<typeof createStaleTracker>;
