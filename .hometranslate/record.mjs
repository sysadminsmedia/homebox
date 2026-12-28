// Records the demo data the preview runs on. Needed only when Homebox's API
// changes shape; the result (fixtures.json) is committed.
//   node record.mjs <homebox backend binary> <built preview dir>
import { spawn } from "node:child_process";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { launch, resolve, serve } from "../../preview/lib.mjs";

const [, , binary, dir] = process.argv;
const here = new URL(".", import.meta.url).pathname;
const data = await mkdtemp(join(tmpdir(), "ht-record-"));
const port = 20000 + Math.floor(Math.random() * 20000);
const api = `http://127.0.0.1:${port}`;

const backend = spawn(binary, [], {
  cwd: data,
  stdio: process.env.HT_DEBUG ? "inherit" : "ignore",
  env: {
    PATH: process.env.PATH, HOME: data,
    HBOX_DEMO: "true",
    HBOX_WEB_PORT: String(port), HBOX_WEB_HOST: "127.0.0.1",
    HBOX_STORAGE_CONN_STRING: `file://${data}`,
    HBOX_DATABASE_SQLITE_PATH: `${data}/hb.db?_pragma=busy_timeout=2000&_pragma=journal_mode=WAL&_fk=1&_time_format=sqlite`,
    HBOX_AUTH_API_KEY_PEPPER: "recording-only-pepper-not-for-production-use",
    HBOX_OPTIONS_ALLOW_ANALYTICS: "false",
    HBOX_OPTIONS_GITHUB_RELEASE_CHECK: "false",
  },
});

try {
  const sleep = ms => new Promise(r => setTimeout(r, ms));
  let cookie = "";
  async function call(method, path, body) {
    const r = await fetch(`${api}/api/v1${path}`, {
      method,
      headers: { "Content-Type": "application/json", cookie },
      body: body && JSON.stringify(body),
    });
    const set = r.headers.getSetCookie().map(c => c.split(";")[0]);
    if (set.length) cookie = set.join("; ");
    if (!r.ok) console.warn(`${method} ${path}: ${r.status} ${(await r.text()).slice(0, 200)}`);
    else return r.status === 204 ? null : r.json().catch(() => null);
  }

  for (let i = 0; i < 60; i++, await sleep(500)) if (await fetch(`${api}/api/v1/status`).then(r => r.ok, () => false)) break;
  for (let i = 0; i < 30 && !cookie; i++, await sleep(1000)) {
    await call("POST", "/users/login", { username: "demo@example.com", password: "demodemo", stayLoggedIn: true });
  }
  await sleep(2000); // demo items arrive just after the demo user

  const items = (await call("GET", "/entities")).items;
  const item = items.find(i => /Deadbolt/.test(i.name)) ?? items[0];
  const location = item.parent ?? item.location ?? items.find(i => i.entityType?.isLocation);
  const tags = await call("GET", "/tags");
  const day = n => new Date(Date.now() + n * 864e5).toISOString().slice(0, 10);
  const none = "0001-01-01";
  await call("POST", `/entities/${item.id}/maintenance`, { name: "Replace batteries", description: "Four AA cells", cost: "6", completedDate: none, scheduledDate: day(14) });
  await call("POST", `/entities/${item.id}/maintenance`, { name: "Oil the bolt", description: "", cost: "0", completedDate: day(-40), scheduledDate: day(-42) });
  const template = await call("POST", "/templates", {
    name: "Z-Wave sensor", description: "Battery-powered sensors", notes: "", defaultQuantity: 1, defaultName: "Sensor",
    defaultInsured: false, defaultLifetimeWarranty: false, includeWarrantyFields: true, includePurchaseFields: true, includeSoldFields: true,
    fields: [{ id: "00000000-0000-0000-0000-000000000000", name: "Battery", type: "text", textValue: "CR2032" }],
  });
  const labelTemplate = await call("POST", "/label-templates", {
    name: "Shelf label", description: "62 mm tape", width: 62, height: 29, dpi: 300, isShared: false,
    offsetX: 0, offsetY: 0, outputFormat: "png", canvasData: {}, preset: null, mediaType: null, sheetLayout: null,
  });
  await call("POST", "/notifiers", { name: "Phone", url: "ntfy://ntfy.sh/homebox", isActive: true });
  await call("POST", "/groups/invitations", { uses: 5, expiresAt: new Date(Date.now() + 7 * 864e5).toISOString() });
  await call("POST", "/users/self/api-keys", { name: "Home Assistant", expiresAt: null });

  const ids = { item: item.id, location: location?.id, tag: tags[0].id, template: template?.id, labelTemplate: labelTemplate?.id };
  console.log("ids", ids);

  const scenes = JSON.parse(await readFile(join(here, "scenes.json"), "utf8")).map(s => resolve(s, ids));
  const server = await serve(dir, { api });
  const browser = await launch();
  const responses = {};

  const queue = scenes.filter(s => !s.match);
  const visit = async scene => {
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, locale: "en-US" });
    if (scene.session !== "signed-out") {
      await ctx.addCookies(cookie.split("; ").map(c => ({ name: c.split("=")[0], value: c.slice(c.indexOf("=") + 1), url: server.url })));
    }
    await ctx.addInitScript(() => { window.__HT__ = { record: true }; });
    const page = await ctx.newPage();
    const reads = [];
    page.on("response", r => {
      const u = new URL(r.url());
      if (!u.pathname.startsWith("/api/") || r.request().method() !== "GET") return;
      if (!(r.headers()["content-type"] || "").startsWith("application/json")) return;
      u.searchParams.sort();
      const q = u.searchParams.toString();
      // A signed-out 401 must not shadow the real answer.
      if (r.status() === 401) return;
      reads.push(r.json().then(body => (responses[u.pathname + (q ? "?" + q : "")] = { status: r.status(), body }), () => {}));
    });
    const u = new URL(server.url);
    if (scene.session) u.searchParams.set("ht-session", scene.session);
    await page.goto(u.href, { waitUntil: "networkidle" }).catch(() => {});
    await page.evaluate(s => window.__HT__.show?.(s), scene).catch(() => {});
    await page.waitForTimeout(800);
    await Promise.all(reads);
    await ctx.close();
  };
  await Promise.all(Array.from({ length: 6 }, async () => {
    for (let s; (s = queue.shift()); ) await visit(s);
  }));
  await browser.close();
  server.close();
  const sorted = Object.fromEntries(Object.entries(responses).sort(([a], [b]) => (a < b ? -1 : 1)));
  await writeFile(join(here, "fixtures.json"), JSON.stringify({ ids, responses: sorted }, null, 1) + "\n");
  console.log(`recorded ${Object.keys(sorted).length} responses`);
} finally {
  backend.kill();
  await rm(data, { recursive: true, force: true });
}
