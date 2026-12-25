import type { Ref } from "vue";
import { createDataRefresh, createRefreshRegistry, type RefreshHandler } from "~~/lib/mobile/refresh";

const registry = createRefreshRegistry();

/** Runs what the mounted page registered; false if any part failed. */
export function runPageRefresh() {
  return registry.run();
}

/**
 * Reloads part of the current page on pull-to-refresh, for as long as the calling
 * component lives. See RefreshHandler for the contract.
 */
export function onPageRefresh(handler: RefreshHandler) {
  onScopeDispose(registry.register(handler));
}

/** The data of an API response, throwing where the response reports an error. */
export function unwrap<T>(response: { data: T; error?: unknown }): T {
  if (response.error) {
    throw new Error("request failed");
  }
  return response.data;
}

/**
 * onPageRefresh for data held in a ref; see createDataRefresh. `pending` is that
 * of the useAsyncData that otherwise fills the ref.
 */
export function onDataRefresh<T>(target: Ref<T>, pending: Ref<boolean>, load: () => Promise<T>, key?: () => unknown) {
  const settled = () => until(pending).toBe(false);
  const { handler, dispose } = createDataRefresh(target, load, key, settled);
  onPageRefresh(handler);
  onScopeDispose(dispose);
}
