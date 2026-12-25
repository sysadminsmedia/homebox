import { afterEach, describe, expect, test, vi } from "vitest";
import { configureRequestHooks, Requests } from "../requests/requests";
import { createRequestHooks, type GuardOptions } from "./guard";
import { createStaleTracker } from "./stale";

afterEach(() => {
  configureRequestHooks(null);
  vi.unstubAllGlobals();
});

/** A second tab is a second copy of the module over the same storage. */
async function openTab() {
  vi.resetModules();
  return await import("../../composables/use-connectivity");
}

async function twoTabs() {
  const stored = new Map<string, string>();
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => stored.get(key) ?? null,
    setItem: (key: string, value: string) => void stored.set(key, value),
    removeItem: (key: string) => void stored.delete(key),
  });
  return [await openTab(), await openTab()] as const;
}

type Tab = Awaited<ReturnType<typeof openTab>>;

function requestsFrom(tab: Tab, clearCaches: () => Promise<boolean>) {
  configureRequestHooks(
    createRequestHooks({
      monitor: { status: () => "online", reportSuccess() {}, reportFailure() {} } as unknown as GuardOptions["monitor"],
      stale: createStaleTracker(),
      owner: tab.cacheOwner,
      session: tab.offlineSession,
      clearCaches,
      networkOnly: () => false,
      notify() {},
    })
  );
  return new Requests("");
}

const self = (id: string, status = 200) =>
  new Response(JSON.stringify({ item: { id } }), { status, headers: { "Content-Type": "application/json" } });

describe("sessions across tabs", () => {
  test("ignores an answer that arrives after another tab switched accounts", async () => {
    const [a, b] = await twoTabs();
    const clearCaches = vi.fn(async () => true);
    const requests = requestsFrom(a, clearCaches);
    const interceptor = vi.fn();
    requests.addResponseInterceptor(interceptor);
    vi.stubGlobal("fetch", async () => {
      b.startOfflineSession();
      b.cacheOwner.set("b");
      return self("a", 401);
    });

    await requests.get({ url: "/api/v1/users/self" });
    expect(interceptor).not.toHaveBeenCalled();
    expect(clearCaches).not.toHaveBeenCalled();
    expect(a.cacheOwner.get()).toBe("b");
  });

  test("leaves the owner alone when another tab switches during clearing", async () => {
    const [a, b] = await twoTabs();
    const requests = requestsFrom(a, async () => {
      b.startOfflineSession();
      b.cacheOwner.set("b");
      return true;
    });
    vi.stubGlobal("fetch", async () => self("a"));

    await requests.get({ url: "/api/v1/users/self" });
    expect(a.cacheOwner.get()).toBe("b");
  });
});
