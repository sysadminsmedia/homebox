// Fork: queued offline writes belong to the account that made them.
import { IDBFactory } from "fake-indexeddb";
import { beforeEach, describe, expect, test, vi } from "vitest";

const fetchMock = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>();

vi.mock("../requests/access", () => ({
  AccessRedirectError: class AccessRedirectError extends Error {},
  accessFetch: (url: string, init?: RequestInit) => fetchMock(url, init),
}));

const json = (status: number, data: unknown) =>
  new Response(JSON.stringify(data), { status, headers: { "Content-Type": "application/json" } });

const patch = (entityId: string) => ({
  kind: "patch" as const,
  entityId,
  url: `/api/v1/entities/${entityId}`,
  body: { id: entityId, quantity: 2 },
  tenant: "default",
  headers: {},
  queuedAt: new Date().toISOString(),
  entityName: entityId,
});

const ctx = { tenant: "default", headers: {}, attachmentToken: null };

/** Fresh database and fresh module state, as after an app start. */
async function load() {
  vi.resetModules();
  const store = await import("./store");
  const sync = await import("./sync");
  return { store, sync };
}

beforeEach(() => {
  globalThis.indexedDB = new IDBFactory();
  fetchMock.mockReset();
});

describe("outbox owner", () => {
  test("only the signed-in account sees its entries; entries without owner count for everyone", async () => {
    const { store } = await load();
    await store.addOutbox(patch("legacy")); // queued before owners existed
    await store.setOutboxUser("anna");
    await store.addOutbox(patch("a1"));
    await store.setOutboxUser("ben");
    await store.addOutbox(patch("b1"));

    expect((await store.listOutbox()).map(e => (e as { entityId: string }).entityId)).toEqual(["legacy", "b1"]);
    expect(await store.countOutbox()).toBe(3);

    await store.setOutboxUser("anna");
    expect((await store.listOutbox()).map(e => (e as { entityId: string }).entityId)).toEqual(["legacy", "a1"]);
  });

  test("the owner is remembered across app starts", async () => {
    let { store } = await load();
    await store.setOutboxUser("anna");
    ({ store } = await load()); // same database, new app start
    await store.loadOutboxUser();
    await store.addOutbox(patch("a1"));
    await store.setOutboxUser("ben");
    expect(await store.listOutbox()).toEqual([]);
  });

  test("a name from the server during the start-up read is not overwritten by the stored one", async () => {
    let { store } = await load();
    await store.setOutboxUser("anna");
    ({ store } = await load());
    const loading = store.loadOutboxUser();
    await store.setOutboxUser("ben"); // /users/self answered first
    await loading;
    await store.addOutbox(patch("b1"));
    expect((await store.listOutbox()).map(e => e.user)).toEqual(["ben"]);
  });
});

describe("flushOutbox asks who is signed in first", () => {
  test.each([
    ["the server fails", () => json(502, { error: "bad gateway" })],
    ["the answer names nobody", () => json(200, { item: {} })],
  ])("nothing goes up when %s", async (_, answer) => {
    const { store, sync } = await load();
    await store.setOutboxUser("anna");
    await store.addOutbox(patch("a1"));
    fetchMock.mockImplementation(() => Promise.resolve(answer()));

    const result = await sync.flushOutbox(ctx);

    expect(result).toEqual({ synced: 0, stoppedBy: "server" });
    expect(fetchMock.mock.calls.map(c => c[0])).toEqual(["/api/v1/users/self"]);
    expect(await store.countOutbox()).toBe(1);
  });

  test("another account signed in: its own entries go up, the others stay", async () => {
    const { store, sync } = await load();
    await store.setOutboxUser("anna");
    await store.addOutbox(patch("a1"));
    fetchMock.mockImplementation((url, init) =>
      Promise.resolve(
        url.endsWith("/users/self") ? json(200, { item: { id: "ben" } }) : json(200, { id: init?.method })
      )
    );

    const result = await sync.flushOutbox(ctx);

    expect(result).toEqual({ synced: 0 });
    expect(fetchMock.mock.calls.map(c => c[0])).toEqual(["/api/v1/users/self"]);
    expect(await store.countOutbox()).toBe(1);

    // Anna signs in again: now they go up.
    fetchMock.mockImplementation((url, init) =>
      Promise.resolve(
        url.endsWith("/users/self") ? json(200, { item: { id: "anna" } }) : json(200, { id: init?.method })
      )
    );
    expect(await sync.flushOutbox(ctx)).toEqual({ synced: 1 });
    expect(await store.countOutbox()).toBe(0);
  });
});
