/**
 * Returns the app's base URL, injected by the Go backend at runtime
 * via window.__HOMEBOX_BASE__ in the served index.html.
 *
 * Named with "use" prefix to follow Nuxt composable conventions (auto-imported
 * from composables/), though it is not reactive — the base path never changes
 * during the lifetime of the app.
 *
 * Note: This composable requires a browser environment (window). It returns "/"
 * if window is unavailable. SSR is not supported.
 */
export function useAppBase(): string {
  if (typeof window === "undefined") return "/";
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  return (window as any).__HOMEBOX_BASE__ || "/";
}

/**
 * Prefixes an app path ("/home") with the base. For full page loads, window.open
 * and raw links: the router adds the base itself, the browser does not.
 */
export function withAppBase(path: string): string {
  return useAppBase() + path.replace(/^\//, "");
}

/**
 * Removes the base from a browser pathname, giving the path the router knows.
 * Use it before comparing window.location.pathname or passing it to navigateTo.
 */
export function stripAppBase(pathname: string): string {
  const base = useAppBase();
  if (pathname === base.replace(/\/$/, "")) return "/";
  return pathname.startsWith(base) ? "/" + pathname.slice(base.length) : pathname;
}

/**
 * Turns the pathname of a scanned URL into a safe router path. The base has to
 * go first, because it can contain dots and the cleanup removes them. Its case
 * is ignored, because some stickers are printed in upper case.
 */
export function scannedPathToRoute(pathname: string): string {
  const base = useAppBase();
  if (pathname.toLowerCase().startsWith(base.toLowerCase())) {
    pathname = base + pathname.slice(base.length);
  }
  return stripAppBase(pathname).replace(/[^a-zA-Z0-9-_/]/g, "");
}
