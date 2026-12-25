import type { Page } from "@playwright/test";
import { expect, test } from "@playwright/test";

// Requests the service worker makes are out of reach of page.route.
test.use({ serviceWorkers: "block" });

const EMAIL = "demo@example.com";
const PASSWORD = process.env.E2E_PASSWORD || "demodemo";

declare global {
  interface Window {
    /** Hold back the completion report for this page, counting from 1, until released. */
    holdPage?: number;
    releasePage?: () => void;
    /** Hold back the device lookup until released. */
    holdLookup?: boolean;
    releaseLookup?: () => void;
  }
}

/** What the fake printer holds and was sent. */
interface Printer {
  loaded: number;
  /** The byte that ended each page: 0x0c, or 0x1a for the last of a job. */
  ends: number[];
}

/**
 * A PT-D610BT on a fake navigator.usb. Status packets have the layout of
 * `packet()` in ptouch-wasm/tests/session.rs. The loaded tape and what was
 * printed live in sessionStorage, to survive a reload.
 */
function installPrinter() {
  const read = () => JSON.parse(sessionStorage.getItem("printer") ?? '{"loaded":12,"ends":[]}') as Printer;
  const replies: Uint8Array[] = [];
  let waiting: ((value: unknown) => void) | undefined;

  const result = (bytes: Uint8Array) => ({ status: "ok", data: new DataView(bytes.buffer) });
  function send(statusType: number) {
    const packet = new Uint8Array(32);
    packet.set([0x80, 0x20, 0x42, 0x30, 0x7c]);
    packet[10] = read().loaded;
    packet[11] = 0x01;
    packet[18] = statusType;
    if (waiting) waiting(result(packet));
    else replies.push(packet);
    waiting = undefined;
  }

  const device = {
    vendorId: 0x04f9,
    productId: 0x20e1,
    configuration: {
      interfaces: [
        {
          interfaceNumber: 0,
          alternate: {
            endpoints: [
              { endpointNumber: 1, direction: "in", type: "bulk" },
              { endpointNumber: 2, direction: "out", type: "bulk" },
            ],
          },
        },
      ],
    },
    async open() {
      if (sessionStorage.getItem("printerOff")) throw new Error("off");
      replies.length = 0;
      waiting = undefined;
    },
    async close() {},
    async selectConfiguration() {},
    async claimInterface() {},
    async releaseInterface() {},
    transferIn() {
      const next = replies.shift();
      return next ? Promise.resolve(result(next)) : new Promise(resolve => (waiting = resolve));
    },
    async transferOut(_endpoint: number, data: Uint8Array) {
      if (data.length === 3 && data[0] === 0x1b && data[1] === 0x69 && data[2] === 0x53) send(0x00);
      if (data.length === 1 && (data[0] === 0x0c || data[0] === 0x1a)) {
        const state = read();
        sessionStorage.setItem("printer", JSON.stringify({ ...state, ends: [...state.ends, data[0]] }));
        const complete = () => {
          send(0x01); // printing completed
          send(0x06); // ready for the next page
        };
        if (state.ends.length + 1 === window.holdPage) window.releasePage = complete;
        else complete();
      }
      return { status: "ok" };
    },
  };

  Object.defineProperty(navigator, "usb", {
    configurable: true,
    value: {
      async getDevices() {
        if (window.holdLookup) await new Promise<void>(resolve => (window.releaseLookup = resolve));
        return [device];
      },
      requestDevice: async () => device,
    },
  });
}

const printer = (page: Page) =>
  page.evaluate(() => JSON.parse(sessionStorage.getItem("printer") ?? '{"loaded":12,"ends":[]}') as Printer);

const load = (page: Page, loaded: number) =>
  page.evaluate(mm => sessionStorage.setItem("printer", JSON.stringify({ loaded: mm, ends: [] })), loaded);

async function login(page: Page) {
  await page.goto("/home");
  await expect(page).toHaveURL("/");
  await page.fill("input[type='text']", EMAIL);
  await page.fill("input[type='password']", PASSWORD);
  await page.click("button[type='submit']");
  await expect(page).toHaveURL("/home");
}

async function create(page: Page, url: string, data: object): Promise<string> {
  const res = await page.request.post(url, { data });
  expect(res.ok()).toBeTruthy();
  return ((await res.json()) as { id: string }).id;
}

const template = (page: Page, name: string, tapeMm: 12 | 24) =>
  create(page, "/api/v1/label-templates", {
    name,
    description: "",
    width: tapeMm === 12 ? 25 : 50,
    height: tapeMm === 12 ? 10.8 : 18.1,
    dpi: 180,
    isShared: false,
    outputFormat: "png",
    preset: `brother_tze_${tapeMm}mm`,
    canvasData: { version: "6.0.0", objects: [] },
  });

/** Queue labels for a new item through the print dialog. */
async function queueItem(page: Page, itemName: string, templateName: string, copies: number) {
  const id = await create(page, "/api/v1/entities", { name: itemName, description: "", quantity: 1 });
  await page.goto(`/item/${id}`);
  await page.getByRole("button", { name: "More print options" }).click();
  await page.getByRole("menuitem", { name: /Choose template/ }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("radio", { name: new RegExp(templateName) }).click();
  await dialog.getByRole("spinbutton", { name: "Copies" }).fill(String(copies));
  await dialog.getByRole("button", { name: "Add to queue" }).click();
  await expect(dialog).toBeHidden();
}

async function queueBothWidths(page: Page) {
  const run = `${Date.now()}-${Math.floor(Math.random() * 1e6)}`; // parallel workers can share a millisecond
  await login(page);
  await template(page, `narrow ${run}`, 12);
  await template(page, `wide ${run}`, 24);
  await queueItem(page, `Narrow thing ${run}`, `narrow ${run}`, 2);
  await queueItem(page, `Wide thing ${run}`, `wide ${run}`, 1);
  await page.goto("/label-templates/queue");
  await expect(page.getByText(`Narrow thing ${run}`)).toBeVisible();
  await expect(page.getByText(`Wide thing ${run}`)).toBeVisible();
  return run;
}

test.skip(({ browserName }) => browserName !== "chromium", "WebUSB is Chromium only");
test.beforeEach(({ page }) => page.addInitScript(installPrinter));

test("prints two widths with one cassette swap", async ({ page }) => {
  await queueBothWidths(page);
  await page.getByRole("button", { name: "Print queue", exact: true }).click();

  const prompt = page.getByRole("alertdialog");
  await expect(prompt).toContainText("Load the 24 mm cassette");
  // One job: the empty lead page, then both labels, only the last one ending it.
  expect((await printer(page)).ends).toEqual([0x0c, 0x0c, 0x1a]);

  await load(page, 24);
  await prompt.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByText("The queue is empty.")).toBeVisible();
  expect((await printer(page)).ends).toEqual([0x0c, 0x1a]);
});

test("keeps what did not print", async ({ page }) => {
  const run = await queueBothWidths(page);
  await page.getByRole("button", { name: "Print queue", exact: true }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Stop" }).click();

  await page.reload();
  await expect(page.getByText(`Wide thing ${run}`)).toBeVisible();
  await expect(page.getByText(`Narrow thing ${run}`)).toBeHidden();
});

test("removes the label that was printing when the page was left", async ({ page }) => {
  const run = await queueBothWidths(page);
  await page.evaluate(() => (window.holdPage = 2)); // the first label, after the empty lead page
  await page.getByRole("button", { name: "Print queue", exact: true }).click();
  await page.waitForFunction(() => !!window.releasePage);

  await page.getByRole("link", { name: "Back" }).click();
  await expect(page).toHaveURL(/\/label-templates$/);
  await page.evaluate(() => window.releasePage!());
  // The job is closed behind the label in progress.
  await expect.poll(async () => (await printer(page)).ends.length).toBe(3);

  await page.reload();
  await page.goto("/label-templates/queue");
  await expect(page.getByRole("spinbutton", { name: `Copies of Narrow thing ${run}` })).toHaveValue("1");
});

test("still queues a label when its name cannot be fetched", async ({ page }) => {
  const run = `${Date.now()}-${Math.floor(Math.random() * 1e6)}`;
  await login(page);
  await template(page, `narrow ${run}`, 12);
  const id = await create(page, "/api/v1/entities", { name: `Thing ${run}`, description: "", quantity: 1 });
  await page.goto(`/item/${id}`);
  await expect(page.getByRole("button", { name: "More print options" })).toBeVisible();
  await page.route(`**/api/v1/entities/${id}`, route => route.abort());

  await page.getByRole("button", { name: "More print options" }).click();
  await page.getByRole("menuitem", { name: /Choose template/ }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("radio", { name: new RegExp(`narrow ${run}`) }).click();
  await dialog.getByRole("button", { name: "Add to queue" }).click();

  await expect(page.getByText("Labels added to the print queue: 1")).toBeVisible();
});

test("does not let a second tab print the same queue", async ({ page, context }) => {
  await queueBothWidths(page);
  await page.getByRole("button", { name: "Print queue", exact: true }).click();
  await expect(page.getByRole("alertdialog")).toBeVisible();

  const second = await context.newPage();
  await second.addInitScript(installPrinter);
  await second.goto("/label-templates/queue");
  await second.getByRole("button", { name: "Print queue", exact: true }).click();

  await expect(second.getByText("This queue is already printing in another tab.")).toBeVisible();
  expect((await printer(second)).ends).toEqual([]);
});

/** A template and items for it, with the items put straight into the stored queue. */
async function seed(page: Page, copies: number[], height = 10.8) {
  const run = `${Date.now()}-${Math.floor(Math.random() * 1e6)}`;
  await login(page);
  const res = await page.request.get("/api/v1/users/self");
  const { item: user } = (await res.json()) as { item: { id: string; defaultGroupId: string } };
  const templateId = await create(page, "/api/v1/label-templates", {
    name: `seeded ${run}`,
    description: "",
    width: 25,
    height,
    dpi: 180,
    isShared: false,
    outputFormat: "png",
    preset: "brother_tze_12mm",
    canvasData: { version: "6.0.0", objects: [] },
  });
  const entries = [];
  for (const [index, count] of copies.entries()) {
    const name = `Seeded ${index} ${run}`;
    const entityId = await create(page, "/api/v1/entities", { name, description: "", quantity: 1 });
    entries.push({ id: `${run}-${index}`, templateId, kind: "item", entityId, name, copies: count });
  }
  await page.evaluate(
    ([key, value]) => localStorage.setItem(key!, value!),
    [`homebox/label-queue/v1/${user.id}/${user.defaultGroupId}`, JSON.stringify(entries)]
  );
  await page.goto("/label-templates/queue");
  await expect(page.getByText(entries[0]!.name)).toBeVisible();
  return { run, templateId, entries };
}

const printButton = (page: Page) => page.getByRole("button", { name: "Print queue", exact: true });

test("prints nothing of a group when one label cannot be rendered", async ({ page }) => {
  const { entries } = await seed(page, [1, 1]);
  await page.route("**/label-templates/*/render", route =>
    route.request().postData()?.includes(entries[1]!.entityId) ? route.abort() : route.continue()
  );
  await printButton(page).click();

  const row = page.getByRole("listitem").filter({ hasText: entries[1]!.name });
  await expect(row).toContainText("Try again, or remove it if the item was deleted.");
  expect((await printer(page)).ends).toEqual([]);
});

test("names the label whose height does not fit the tape, before printing", async ({ page }) => {
  const { entries } = await seed(page, [1], 12);
  await printButton(page).click();

  const row = page.getByRole("listitem").filter({ hasText: entries[0]!.name });
  await expect(row).toContainText("doesn't fit 12 mm tape");
  expect((await printer(page)).ends).toEqual([]);
});

test("asks again when Continue is pressed before the printer is ready", async ({ page }) => {
  await queueBothWidths(page);
  await printButton(page).click();
  const prompt = page.getByRole("alertdialog");
  const proceed = prompt.getByRole("button", { name: "Continue" });
  await expect(proceed).toBeFocused();

  await page.evaluate(() => sessionStorage.setItem("printerOff", "1"));
  await proceed.click();
  await expect(prompt).toContainText("Couldn't reach the printer");

  await page.evaluate(() => sessionStorage.removeItem("printerOff"));
  await load(page, 24);
  await proceed.click();
  await expect(page.getByText("The queue is empty.")).toBeVisible();
});

test("keeps Print disabled while a label is still printing", async ({ page }) => {
  await seed(page, [2]);
  await page.evaluate(() => (window.holdPage = 2));
  await printButton(page).click();
  await page.waitForFunction(() => !!window.releasePage);

  await page.getByRole("link", { name: "Back" }).click();
  await page.getByRole("link", { name: /Print queue/ }).click();
  await expect(printButton(page)).toBeDisabled();
  await page.evaluate(() => window.releasePage!());
  await expect(printButton(page)).toBeEnabled();
});

test("shows the number of copies that will print", async ({ page }) => {
  const { entries } = await seed(page, [100]);
  const field = page.getByRole("spinbutton", { name: `Copies of ${entries[0]!.name}` });
  await field.fill("500");
  await field.blur();
  await expect(field).toHaveValue("100");
});

test("says when an addition is over the 100 copy limit", async ({ page }) => {
  const { run, entries } = await seed(page, [100]);
  await page.goto(`/item/${entries[0]!.entityId}`);
  await page.getByRole("button", { name: "More print options" }).click();
  await page.getByRole("menuitem", { name: /Choose template/ }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("radio", { name: new RegExp(`seeded ${run}`) }).click();
  await dialog.getByRole("button", { name: "Add to queue" }).click();
  await expect(page.getByText("A queued label holds at most 100 copies.")).toBeVisible();
});

test("offers to retry when the templates cannot be loaded", async ({ page }) => {
  const { entries } = await seed(page, [1]);
  await page.route("**/api/v1/label-templates", route => route.abort());
  await page.reload();
  const retry = page.getByRole("button", { name: "Retry" });
  await expect(retry).toBeVisible();

  await page.unroute("**/api/v1/label-templates");
  await retry.click();
  await expect(page.getByText(entries[0]!.name)).toBeVisible();
});

test("does not reprint what another tab printed while the printer was being found", async ({ page }) => {
  const { entries } = await seed(page, [2, 1]);
  await page.evaluate(() => (window.holdLookup = true));
  await printButton(page).click();
  await page.waitForFunction(() => !!window.releaseLookup);

  // Another tab prints the first entry. No storage event reaches the tab that wrote it.
  await page.evaluate(id => {
    const key = Object.keys(localStorage).find(k => k.startsWith("homebox/label-queue/"))!;
    const left = (JSON.parse(localStorage.getItem(key)!) as { entityId: string }[]).filter(e => e.entityId !== id);
    localStorage.setItem(key, JSON.stringify(left));
    window.holdLookup = false;
    window.releaseLookup!();
  }, entries[0]!.entityId);

  await expect(page.getByText("The queue is empty.")).toBeVisible();
  // One job of one label: the lead page and that label.
  expect((await printer(page)).ends).toEqual([0x0c, 0x1a]);
});

/** What switching collection in another tab looks like from this one. */
const switchCollectionElsewhere = (page: Page) =>
  page.evaluate(() => {
    const key = "homebox/preferences/location";
    const newValue = JSON.stringify({ ...JSON.parse(localStorage.getItem(key) ?? "{}"), collectionId: "elsewhere" });
    localStorage.setItem(key, newValue);
    window.dispatchEvent(new StorageEvent("storage", { key, newValue, storageArea: localStorage }));
  });

/** The stored queues, as collection to number of copies. */
const queued = (page: Page) =>
  page.evaluate(() =>
    Object.fromEntries(
      Object.keys(localStorage)
        .filter(key => key.startsWith("homebox/label-queue/"))
        .map(key => [
          key.split("/").pop()!,
          (JSON.parse(localStorage.getItem(key)!) as { copies: number }[]).reduce((sum, e) => sum + e.copies, 0),
        ])
    )
  );

test("queues from the dialog into the collection it was opened in", async ({ page }) => {
  const { run, entries } = await seed(page, [1]);
  const before = await queued(page);
  const id = entries[0]!.entityId;
  await page.goto(`/item/${id}`);
  await expect(page.getByRole("button", { name: "More print options" })).toBeVisible();
  let release!: () => void;
  const held = new Promise<void>(resolve => (release = resolve));
  await page.route(`**/api/v1/entities/${id}`, async route => {
    await held;
    await route.continue();
  });

  await page.getByRole("button", { name: "More print options" }).click();
  await page.getByRole("menuitem", { name: /Choose template/ }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("radio", { name: new RegExp(`seeded ${run}`) }).click();
  await dialog.getByRole("button", { name: "Add to queue" }).click();
  await switchCollectionElsewhere(page);
  release();

  await expect(page.getByText("Labels added to the print queue: 1")).toBeVisible();
  const [collection] = Object.keys(before);
  expect(await queued(page)).toEqual({ [collection!]: 2 });
});

test("queues from batch print into the collection the page shows", async ({ page }) => {
  const { entries } = await seed(page, [1]);
  const [collection] = Object.keys(await queued(page));
  await page.goto("/label-templates/batch");
  await page.getByPlaceholder("Search").last().fill(entries[0]!.name);
  await page.getByRole("checkbox", { name: entries[0]!.name }).click();
  await page.getByRole("combobox", { name: "Choose a template" }).click();
  await page
    .getByRole("option", { name: /seeded/ })
    .first()
    .click();
  await switchCollectionElsewhere(page);
  await page.getByRole("button", { name: "Add to queue" }).click();

  await expect(page.getByText("Labels added to the print queue: 1")).toBeVisible();
  expect(await queued(page)).toEqual({ [collection!]: 2 });
});

test("stays on its own collection's queue when another tab switches", async ({ page }) => {
  const { entries } = await seed(page, [1]);
  await switchCollectionElsewhere(page);

  await expect(page.getByText(entries[0]!.name)).toBeVisible();
  await printButton(page).click();
  await expect(page.getByText("The queue is empty.")).toBeVisible();
  expect((await printer(page)).ends).toEqual([0x0c, 0x1a]);
});

test("queues into the dialog's collection when another tab switched while it was open", async ({ page }) => {
  const { run, entries } = await seed(page, [1]);
  const [collection] = Object.keys(await queued(page));
  await page.goto(`/item/${entries[0]!.entityId}`);
  await page.getByRole("button", { name: "More print options" }).click();
  await page.getByRole("menuitem", { name: /Choose template/ }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("radio", { name: new RegExp(`seeded ${run}`) }).click();
  await switchCollectionElsewhere(page);
  await dialog.getByRole("button", { name: "Add to queue" }).click();

  await expect(page.getByText("Labels added to the print queue: 1")).toBeVisible();
  expect(await queued(page)).toEqual({ [collection!]: 2 });
});
