import type { Page } from "@playwright/test";
import { expect, test } from "@playwright/test";

const EMAIL = "demo@example.com";
const PASSWORD = process.env.E2E_PASSWORD || "demodemo";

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
        send(0x01); // printing completed
        send(0x06); // ready for the next page
      }
      return { status: "ok" };
    },
  };

  Object.defineProperty(navigator, "usb", {
    configurable: true,
    value: { getDevices: async () => [device], requestDevice: async () => device },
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
