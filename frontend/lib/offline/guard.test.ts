import { afterEach, describe, expect, test, vi } from "vitest";
import { configureRequestHooks, Requests } from "../requests/requests";
import { createRequestHooks, type GuardOptions } from "./guard";
import { createStaleTracker } from "./stale";

afterEach(() => {
  configureRequestHooks(null);
  vi.unstubAllGlobals();
});

function setup(options: { status?: "online" | "offline" | "unreachable"; owner?: string; clears?: boolean } = {}) {
  let owner: string | null = options.owner ?? null;
  const status = options.status ?? "online";
  const monitor = {
    status: () => status,
    writesBlocked: vi.fn(() => status !== "online"),
    reportSuccess: vi.fn(),
    reportFailure: vi.fn(),
    uploadStarted: vi.fn(),
    uploadFinished: vi.fn(),
  };
  const notify = vi.fn();
  const clearCaches = vi.fn(async () => options.clears ?? true);
  const stale = createStaleTracker();
  let session = 0;
  const adopted = vi.fn();
  configureRequestHooks(
    createRequestHooks({
      session: () => session,
      adopted,
      monitor: monitor as unknown as GuardOptions["monitor"],
      stale,
      owner: { get: () => owner, set: id => (owner = id) },
      clearCaches,
      networkOnly: () => false,
      notify,
    })
  );
  const endSession = () => void (session += 1);
  return { requests: new Requests(""), monitor, notify, clearCaches, owner: () => owner, stale, adopted, endSession };
}

const json = (body: unknown = {}, headers: Record<string, string> = {}, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json", ...headers } });

function server(handler: (url: string, init: RequestInit) => Response | Promise<Response>) {
  const fetcher = vi.fn(async (url: string, init: RequestInit) => handler(url, init));
  vi.stubGlobal("fetch", fetcher);
  return fetcher;
}

describe("write guard", () => {
  test.each(["offline", "unreachable"] as const)("sends no write while %s", async status => {
    const fetcher = server(() => json());
    const { requests, notify } = setup({ status });

    for (const send of [requests.post, requests.put, requests.patch, requests.delete]) {
      const result = await send.call(requests, { url: "/api/v1/entities/1" });
      expect(result).toMatchObject({ error: true, status: 0, refused: true });
    }
    expect(fetcher).not.toHaveBeenCalled();
    expect(notify).toHaveBeenCalledWith("read-only");
  });

  test("lets signing in and label previews through", async () => {
    const fetcher = server(() => json());
    const { requests, notify } = setup({ status: "unreachable" });

    await requests.post({ url: "/api/v1/users/login" });
    await requests.post({ url: "/api/v1/users/login/passkey/finish" });
    await requests.post({ url: "/api/v1/label-templates/1/render" });
    expect(fetcher).toHaveBeenCalledTimes(3);
    expect(notify).not.toHaveBeenCalled();
  });

  test("resolves, rather than rejects, when the network fails", async () => {
    server(() => Promise.reject(new TypeError("Failed to fetch")));
    const { requests, monitor, notify } = setup();

    await expect(requests.get({ url: "/api/v1/tags" })).resolves.toMatchObject({ status: 0, networkError: true });
    expect(notify).not.toHaveBeenCalled();
    await requests.put({ url: "/api/v1/tags/1" });
    expect(notify).toHaveBeenCalledWith("unreachable");
    expect(monitor.reportFailure).toHaveBeenCalledTimes(2);
  });

  test("still rejects a cancelled request", async () => {
    server(() => Promise.reject(new DOMException("cancelled", "AbortError")));
    const { requests } = setup();
    await expect(requests.get({ url: "/api/v1/tags" })).rejects.toThrow("cancelled");
  });

  test("treats a proxy's gateway error as no answer", async () => {
    server(() => new Response("Bad gateway", { status: 502 }));
    const { requests, monitor } = setup();
    expect(await requests.get({ url: "/api/v1/tags" })).toMatchObject({ error: true, networkError: true });
    expect(monitor.reportFailure).toHaveBeenCalled();
  });

  test("tells the service worker to go straight to the cache while out of reach", async () => {
    const fetcher = server(() => json({}, { "X-HB-Cache": "hit" }));
    const { requests } = setup({ status: "unreachable", owner: "u1" });

    expect(await requests.get({ url: "/api/v1/tags" })).toMatchObject({ fromCache: true, error: false });
    expect(fetcher.mock.calls[0]![1].headers).toMatchObject({ "X-HB-Offline": "1", "X-HB-Owner": "u1" });
  });
});

describe("a session that has ended", () => {
  test("has its late answers kept from the interceptors", async () => {
    const { requests, endSession } = setup();
    const interceptor = vi.fn();
    requests.addResponseInterceptor(interceptor);
    server(() => {
      endSession();
      return json({}, {}, 401);
    });
    await requests.get({ url: "/api/v1/tags" });
    expect(interceptor).not.toHaveBeenCalled();

    server(() => json({}, {}, 401));
    await requests.get({ url: "/api/v1/tags" });
    expect(interceptor).toHaveBeenCalled();
  });
});

describe("saving over cached data", () => {
  test("is refused until the page holding it has been left", async () => {
    let cached = true;
    const fetcher = server(() => json({}, cached ? { "X-HB-Cache": "hit" } : {}));
    const { requests, notify, stale } = setup();

    await requests.get({ url: "/api/v1/entities/1" });
    expect(await requests.put({ url: "/api/v1/entities/1" })).toMatchObject({ refused: true });
    expect(await requests.delete({ url: "/api/v1/entities/1/attachments/2" })).toMatchObject({ refused: true });
    expect(notify).toHaveBeenCalledWith("stale");

    // A form opened on the cached values still holds them after this.
    cached = false;
    await requests.get({ url: "/api/v1/entities/1" });
    expect(await requests.put({ url: "/api/v1/entities/1" })).toMatchObject({ refused: true });

    stale.leftPage();
    fetcher.mockClear();
    await requests.put({ url: "/api/v1/entities/1" });
    expect(fetcher).toHaveBeenCalledTimes(1);
  });

  test("leaves other records, creation and preference sync alone", async () => {
    server(() => json({}, { "X-HB-Cache": "hit" }));
    const { requests } = setup();
    await requests.get({ url: "/api/v1/entities/1" });
    await requests.get({ url: "/api/v1/entities" });
    await requests.get({ url: "/api/v1/users/self/settings" });

    expect((await requests.post({ url: "/api/v1/entities" })).refused).toBeUndefined();
    expect((await requests.put({ url: "/api/v1/users/self/settings" })).refused).toBeUndefined();
    expect((await requests.put({ url: "/api/v1/tags/9" })).refused).toBeUndefined();
  });

  test("covers maintenance entries listed under their item", async () => {
    server(() => json([], { "X-HB-Cache": "hit" }));
    const { requests } = setup();
    await requests.get({ url: "/api/v1/entities/1/maintenance?status=both" });
    expect(await requests.put({ url: "/api/v1/maintenance/7" })).toMatchObject({ refused: true });
  });
});

describe("cache owner", () => {
  const self = (id: string, headers: Record<string, string> = {}) => json({ item: { id } }, headers);

  test("empties the cache when another account appears", async () => {
    server(() => self("u2"));
    const { requests, clearCaches, owner, adopted } = setup({ owner: "u1" });
    await requests.get({ url: "/api/v1/users/self" });
    expect(adopted).toHaveBeenCalled();
    expect(clearCaches).toHaveBeenCalled();
    expect(owner()).toBe("u2");
  });

  test("keeps it for the same account, and ignores cached answers", async () => {
    server(() => self("u2", { "X-HB-Cache": "hit" }));
    const { requests, clearCaches } = setup({ owner: "u1" });
    await requests.get({ url: "/api/v1/users/self" });
    server(() => self("u1"));
    await requests.get({ url: "/api/v1/users/self" });
    expect(clearCaches).not.toHaveBeenCalled();
  });

  test("ignores an answer that outlived its session", async () => {
    const { requests, owner, endSession } = setup();
    server(() => {
      endSession();
      return self("u1");
    });
    await requests.get({ url: "/api/v1/users/self" });
    expect(owner()).toBeNull();
  });

  test("does not take an owner whose session ended while the caches were emptied", async () => {
    server(() => self("u2"));
    const { requests, owner, adopted, clearCaches, endSession } = setup({ owner: "u1" });
    clearCaches.mockImplementation(async () => {
      endSession();
      return true;
    });
    await requests.get({ url: "/api/v1/users/self" });
    expect(owner()).toBe("u1");
    expect(adopted).not.toHaveBeenCalled();
  });

  test("leaves the owner unset when clearing fails, to try again", async () => {
    server(() => self("u2"));
    const { requests, owner } = setup({ owner: "u1", clears: false });
    await requests.get({ url: "/api/v1/users/self" });
    expect(owner()).toBeNull();
  });
});
