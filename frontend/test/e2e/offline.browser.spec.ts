import { createServer, request as forward, type Server } from "node:http";
import type { AddressInfo, Socket } from "node:net";
import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { setSessionCookies } from "./session";

/**
 * Read-only offline mode against the built app and its real service worker.
 *
 * The browser talks to HomeBox through a proxy that can be cut. Playwright's own
 * offline switch does not reach a service worker's requests in every browser, and
 * cutting the proxy is the case that matters: a phone with a network and no
 * server.
 */
function outage(upstream: string) {
  const target = new URL(upstream);
  const state = { down: false, writes: [] as string[] };
  const sockets = new Set<Socket>();

  const server: Server = createServer((req, res) => {
    if (state.down) {
      req.socket.destroy();
      return;
    }
    if (req.method !== "GET" && req.method !== "HEAD") state.writes.push(`${req.method} ${req.url}`);
    const proxied = forward(
      { host: target.hostname, port: target.port, path: req.url, method: req.method, headers: req.headers },
      answer => {
        res.writeHead(answer.statusCode ?? 502, answer.headers);
        answer.pipe(res);
      }
    );
    proxied.on("error", () => res.destroy());
    req.pipe(proxied);
  });
  server.on("connection", socket => {
    sockets.add(socket);
    socket.on("close", () => sockets.delete(socket));
  });

  return {
    state,
    async start() {
      await new Promise<void>(resolve => server.listen(0, "127.0.0.1", resolve));
      return `http://localhost:${(server.address() as AddressInfo).port}`;
    },
    cut() {
      state.down = true;
      sockets.forEach(socket => socket.destroy());
    },
    async stop() {
      sockets.forEach(socket => socket.destroy());
      await new Promise(resolve => server.close(resolve));
    },
  };
}

async function signUp(request: APIRequestContext) {
  const email = `offline-${Date.now()}-${Math.random().toString(36).slice(2)}@example.com`;
  const password = "correct horse battery staple";
  // Sign-up is rate limited per address.
  await expect(async () => {
    const registered = await request.post("/api/v1/users/register", {
      data: { name: "Offline Test", email, password, token: "" },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });
  const login = await request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  return (await login.json()) as { token: string; attachmentToken: string };
}

/** The app also notices on its own, which takes the banner and its button away mid-click. */
async function reconnect(page: Page) {
  const banner = page.getByTestId("offline-banner");
  await banner
    .getByRole("button", { name: "Retry connection" })
    .click({ timeout: 5_000 })
    .catch(() => undefined);
  await expect(banner).toHaveCount(0, { timeout: 30_000 });
}

/** Waits until the service worker is serving the page, then loads it through the worker. */
async function throughWorker(page: Page, url: string) {
  await page.goto(url);
  await page.waitForFunction(() => !!navigator.serviceWorker.controller, undefined, { timeout: 30_000 });
  await page.reload();
  await page.waitForLoadState("networkidle");
}

test("browses cached data read-only while the server is out of reach", async ({ page, request, baseURL }) => {
  test.setTimeout(150_000);
  const session = await signUp(request);
  const created = await request.post("/api/v1/entities", {
    headers: { Authorization: session.token },
    data: { name: "Offline lantern", description: "", quantity: 3, tagIds: [] },
  });
  expect(created.ok()).toBeTruthy();
  const itemId = ((await created.json()) as { id: string }).id;

  // The app under test is only there when the built frontend is served.
  const worker = await request.get("/sw.js");
  test.skip(!worker.headers()["content-type"]?.includes("javascript"), "needs the built app");

  const proxy = outage(baseURL!);
  const origin = await proxy.start();
  try {
    await setSessionCookies(page, session);
    // The same session, for the proxy's port.
    const cookies = await page.context().cookies();
    await page.context().addCookies(cookies.map(c => ({ ...c, domain: "localhost" })));

    await throughWorker(page, `${origin}/item/${itemId}`);
    await expect(page.getByRole("heading", { name: "Offline lantern" })).toBeVisible();
    await expect(page.getByTestId("offline-banner")).toHaveCount(0);

    proxy.cut();
    proxy.state.writes.length = 0;
    await page.reload();

    // The app shell and the item both come from the cache.
    await expect(page.getByRole("heading", { name: "Offline lantern" })).toBeVisible({ timeout: 30_000 });
    const banner = page.getByTestId("offline-banner");
    await expect(banner).toContainText("viewing cached data (read-only)", { timeout: 30_000 });
    await expect(banner).toContainText("cannot be reached");

    const create = page.getByRole("button", { name: "Create", exact: true });
    await expect(create).toHaveAttribute("aria-disabled", "true");
    await create.click({ force: true });
    await expect(page.getByText("HomeBox is read-only while offline").first()).toBeVisible();
    await expect(page.getByRole("menuitem")).toHaveCount(0);

    proxy.state.down = false;
    await reconnect(page);
    await expect(create).not.toHaveAttribute("aria-disabled", "true");
    // Nothing tried while offline is sent afterwards.
    expect(proxy.state.writes.filter(write => write.includes("/entities"))).toEqual([]);
  } finally {
    await proxy.stop();
  }
});

test("syncs a preference changed offline without undoing its sibling changed elsewhere", async ({
  page,
  request,
  baseURL,
}) => {
  test.setTimeout(150_000);
  const session = await signUp(request);
  const headers = { Authorization: session.token };
  const duplicate = { copyMaintenance: false, copyAttachments: true, copyCustomFields: true, copyPrefixOverride: null };
  const save = async (duplicateSettings: typeof duplicate) => {
    const saved = await request.put("/api/v1/users/self/settings", { headers, data: { duplicateSettings } });
    expect(saved.ok()).toBeTruthy();
  };
  const onServer = async () => {
    const response = await request.get("/api/v1/users/self/settings", { headers });
    return ((await response.json()) as { item: { duplicateSettings: typeof duplicate } }).item.duplicateSettings;
  };
  await save(duplicate);

  const worker = await request.get("/sw.js");
  test.skip(!worker.headers()["content-type"]?.includes("javascript"), "needs the built app");

  const proxy = outage(baseURL!);
  const origin = await proxy.start();
  try {
    await setSessionCookies(page, session);
    const cookies = await page.context().cookies();
    await page.context().addCookies(cookies.map(c => ({ ...c, domain: "localhost" })));
    await throughWorker(page, `${origin}/profile`);

    proxy.cut();
    await page.reload();
    await expect(page.getByTestId("offline-banner")).toBeVisible({ timeout: 30_000 });

    // As another tab would, which is one way a preference changes.
    await page.evaluate(() => {
      const key = "homebox/preferences/location";
      const preferences = JSON.parse(localStorage.getItem(key)!);
      preferences.duplicateSettings.copyMaintenance = true;
      const newValue = JSON.stringify(preferences);
      localStorage.setItem(key, newValue);
      window.dispatchEvent(new StorageEvent("storage", { key, newValue, storageArea: localStorage }));
    });
    await expect
      .poll(() => page.evaluate(() => localStorage.getItem("homebox/preferences/unsynced")))
      .toBe(JSON.stringify({ duplicateSettings: { copyMaintenance: true } }));

    // Another device changes the sibling while this one is still away.
    await save({ ...duplicate, copyAttachments: false });

    proxy.state.down = false;
    await reconnect(page);
    await expect.poll(onServer).toMatchObject({ copyMaintenance: true, copyAttachments: false });
    await expect.poll(() => page.evaluate(() => localStorage.getItem("homebox/preferences/unsynced"))).toBeNull();
  } finally {
    await proxy.stop();
  }
});
