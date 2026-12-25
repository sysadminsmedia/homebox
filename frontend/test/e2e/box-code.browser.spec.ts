import { expect, test, type Page } from "@playwright/test";
import type { WriteInputBarcodeFormat } from "zxing-wasm/writer";
import { renderBarcode } from "./barcode";
import { setSessionCookies } from "./session";

type Field = { name: string; type: string; textValue: string };

async function login(page: Page) {
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: "demodemo", stayLoggedIn: false },
  });
  expect(response.ok()).toBe(true);
  const session = await response.json();
  await setSessionCookies(page, session);
  return { Authorization: String(session.token) };
}

type Headers = Record<string, string>;

async function createItem(page: Page, headers: Headers, name: string, fields: Partial<Field>[]) {
  const locations = await (await page.request.get("/api/v1/entities?isLocation=true", { headers })).json();
  const types = await (await page.request.get("/api/v1/entity-types", { headers })).json();
  const response = await page.request.post("/api/v1/entities", {
    headers,
    data: {
      name,
      quantity: 1,
      parentId: locations.items[0].id,
      entityTypeId: types.find((t: { isLocation: boolean }) => !t.isLocation).id,
      tagIds: [],
      fields,
    },
  });
  expect(response.ok()).toBe(true);
  return (await response.json()).id as string;
}

async function fieldsOf(page: Page, headers: Headers, id: string) {
  const item = await (await page.request.get(`/api/v1/entities/${id}`, { headers })).json();
  return Object.fromEntries((item.fields as Field[]).map(f => [f.name, f.textValue]));
}

/** A camera that only ever sees one barcode of the requested symbology. */
async function showBarcode(page: Page, text: string, format: WriteInputBarcodeFormat = "QRCode") {
  const raster = await renderBarcode(text, format);
  await page.addInitScript(b => {
    const getUserMedia = async () => {
      const off = document.createElement("canvas");
      off.width = b.width;
      off.height = b.height;
      const offCtx = off.getContext("2d")!;
      const img = offCtx.createImageData(b.width, b.height);
      for (let i = 0; i < b.pixels.length; i++) {
        const v = b.pixels[i]!;
        img.data[i * 4] = v;
        img.data[i * 4 + 1] = v;
        img.data[i * 4 + 2] = v;
        img.data[i * 4 + 3] = 255;
      }
      offCtx.putImageData(img, 0, 0);

      const canvas = document.createElement("canvas");
      canvas.width = 640;
      canvas.height = 480;
      canvas.style.cssText = "position:fixed;top:0;left:0;opacity:0.01;pointer-events:none;z-index:-1";
      document.body.appendChild(canvas);
      const context = canvas.getContext("2d", { alpha: false })!;
      const maxW = canvas.width - 80;
      const maxH = canvas.height - 80;
      const ratio = Math.min(maxW / b.width, maxH / b.height);
      const scale = ratio >= 1 ? Math.floor(ratio) : ratio;
      const drawW = Math.round(b.width * scale);
      const drawH = Math.round(b.height * scale);
      const ox = Math.floor((canvas.width - drawW) / 2);
      const oy = Math.floor((canvas.height - drawH) / 2);
      let tick = 0;
      setInterval(() => {
        context.fillStyle = "#fff";
        context.fillRect(0, 0, canvas.width, canvas.height);
        context.imageSmoothingEnabled = false;
        context.drawImage(off, ox, oy, drawW, drawH);
        // A changing pixel keeps the captured stream producing frames.
        context.fillStyle = tick++ % 2 ? "#000" : "#fff";
        context.fillRect(0, 0, 1, 1);
      }, 50);
      return canvas.captureStream(30);
    };
    const device = { deviceId: "cam", groupId: "cam", kind: "videoinput", label: "Back Camera" };
    Object.defineProperty(navigator, "mediaDevices", {
      configurable: true,
      get: () => ({ getUserMedia, enumerateDevices: async () => [device] }),
    });
  }, raster);
}

test.describe("box codes", () => {
  test.describe.configure({ timeout: 120_000 });
  // A service worker would take requests out of reach of page.route.
  test.use({ viewport: { width: 390, height: 844 }, serviceWorkers: "block" });

  // Every run uses its own codes: the demo collection is shared between browsers and retries.
  const unique = () => Math.random().toString(36).slice(2, 8).toUpperCase();

  test("editing keeps other fields, also through the location sync toggle", async ({ page }) => {
    const headers = await login(page);
    const code = unique();
    const id = await createItem(page, headers, `edit ${code}`, [
      { name: "Colour", type: "text", textValue: "red" },
      { name: "Box Code", type: "text", textValue: code },
      { name: "Box Code Raw Value", type: "text", textValue: `WH|${code}` },
    ]);

    await page.goto(`/item/${id}/edit`);
    const box = page.getByRole("textbox", { name: "Box Code" });
    await expect(box).toHaveValue(code);

    const synced = page.waitForResponse(r => r.request().method() === "PUT" && r.url().includes(id));
    await page.getByRole("switch", { name: /sync/i }).click();
    await synced;
    expect(await fieldsOf(page, headers, id)).toEqual({
      Colour: "red",
      "Box Code": code,
      "Box Code Raw Value": `WH|${code}`,
    });

    // A space typed at the end must survive until the next word.
    await box.fill("");
    await box.pressSequentially(`${code} 2`);
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page).toHaveURL(`/item/${id}`);
    expect(await fieldsOf(page, headers, id)).toEqual({ Colour: "red", "Box Code": `${code} 2` });

    await page.getByRole("link", { name: new RegExp(`${code} 2`) }).click();
    await expect(page.getByRole("heading", { name: `Box ${code} 2` })).toBeVisible();
    await expect(page.getByText(`edit ${code}`).first()).toBeVisible();
  });

  test("learns a label, names a box on creation and scans to it", async ({ page }) => {
    const code = unique();
    const label = `https://labels.example.com/box?id=${code}`;
    await showBarcode(page, label);
    // The Create button lives in the sidebar, which a phone keeps folded away.
    await page.setViewportSize({ width: 1280, height: 900 });
    const headers = await login(page);

    await page.goto("/box/labels");
    await page.getByRole("button", { name: "Add label rule" }).click();
    await page.getByRole("textbox", { name: "First label" }).fill(label);
    await page.getByRole("button", { name: code, exact: true }).click();
    await expect(page.getByText("The code is a web address parameter")).toBeVisible();
    await page.getByRole("textbox", { name: "A different label" }).fill(`${label}X`);
    await expect(page.getByText(`Box code read from this label: ${code}X`)).toBeVisible();
    await page.getByRole("textbox", { name: "Rule name" }).fill("Tote labels");
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByRole("switch", { name: "Enable Tote labels" })).toBeChecked();

    // Creating from a location's page fills in where the entry goes.
    const locations = await (await page.request.get("/api/v1/entities?isLocation=true", { headers })).json();
    await page.goto(`/location/${locations.items[0].id}`);
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Item / Asset" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("textbox", { name: /name/i }).first().fill(`scanned ${code}`);
    await dialog.getByRole("button", { name: "Scan box label" }).click();
    await expect(dialog.getByRole("textbox", { name: "Box Code" })).toHaveValue(code, { timeout: 30_000 });
    await dialog.getByRole("button", { name: "Create", exact: true }).click();
    await expect(page).toHaveURL(/\/item\//);
    const id = page.url().split("/item/")[1]!;
    expect(await fieldsOf(page, headers, id)).toEqual({ "Box Code": code, "Box Code Raw Value": label });

    // One match: scanning opens the entry itself.
    await page.goto("/home");
    await page.getByRole("button", { name: "Scanner", exact: true }).click();
    await expect(page).toHaveURL(`/item/${id}`, { timeout: 30_000 });

    // A second entry whose code was typed joins the same box.
    await createItem(page, headers, `typed ${code}`, [
      { name: "Box Code", type: "text", textValue: code.toLowerCase() },
    ]);
    await page.goto("/home");
    await page.getByRole("button", { name: "Scanner", exact: true }).click();
    await expect(page).toHaveURL(/\/box\?scan=/, { timeout: 30_000 });
    await expect(page.getByText(`scanned ${code}`).first()).toBeVisible();
    await expect(page.getByText(`typed ${code}`).first()).toBeVisible();
  });

  test("assigns a box code to several entries at once", async ({ page }) => {
    const headers = await login(page);
    const code = unique();
    const ids = [
      await createItem(page, headers, `bulk a ${code}`, [
        { name: "Box Code", type: "text", textValue: code },
        { name: "Colour", type: "text", textValue: "red" },
      ]),
      await createItem(page, headers, `bulk b ${code}`, [{ name: "Box Code", type: "text", textValue: code }]),
    ];

    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(`/box?code=${code}`);
    await page.getByRole("button", { name: "Table", exact: true }).click();
    await page.getByRole("checkbox").first().click();
    await page.getByRole("button", { name: "Open menu" }).first().click();
    await page.getByRole("menuitem", { name: "Set Box Code" }).click();

    const box = page.getByRole("dialog").getByRole("textbox", { name: "Box Code" });
    await expect(box).toHaveValue(code);
    await box.fill(`${code}-NEW`);
    await page.getByRole("button", { name: "Apply to selected" }).click();
    await expect(page.getByText("2 updated")).toBeVisible();

    expect(await fieldsOf(page, headers, ids[0]!)).toEqual({ Colour: "red", "Box Code": `${code}-NEW` });
    expect(await fieldsOf(page, headers, ids[1]!)).toEqual({ "Box Code": `${code}-NEW` });
  });

  test("a lookup still pending does not pull the user back to its match", async ({ page }) => {
    const headers = await login(page);
    const code = unique();
    await createItem(page, headers, `slow ${code}`, [{ name: "Box Code", type: "text", textValue: code }]);

    let release = () => {};
    const released = new Promise<void>(resolve => (release = resolve));
    await page.route(
      url => url.pathname === "/api/v1/entities" && url.searchParams.has("fields"),
      async route => {
        await released;
        await route.continue();
      }
    );

    await page.goto(`/box?scan=${code}`);
    await page.getByRole("button", { name: "Box labels" }).click();
    await expect(page).toHaveURL("/box/labels");

    // The last search of a scan is the one by box code; its match would open the entry.
    const answered = page.waitForResponse(r =>
      new URL(r.url()).searchParams.getAll("fields").some(f => f.startsWith("Box Code="))
    );
    release();
    await answered;
    await page.waitForTimeout(1000);
    await expect(page).toHaveURL("/box/labels");
  });

  test("scans a Code 128 box label inline and opens it from the scanner", async ({ page }) => {
    const code = `BIN-${unique()}`;
    await showBarcode(page, code, "Code128");
    await page.setViewportSize({ width: 1280, height: 900 });
    const headers = await login(page);

    const locations = await (await page.request.get("/api/v1/entities?isLocation=true", { headers })).json();
    await page.goto(`/location/${locations.items[0].id}`);
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Item / Asset" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("textbox", { name: /name/i }).first().fill(`c128 ${code}`);
    await dialog.getByRole("button", { name: "Scan box label" }).click();
    await expect(dialog.getByRole("textbox", { name: "Box Code" })).toHaveValue(code, { timeout: 30_000 });
    await dialog.getByRole("button", { name: "Create", exact: true }).click();
    await expect(page).toHaveURL(/\/item\//);
    const id = page.url().split("/item/")[1]!;
    expect(await fieldsOf(page, headers, id)).toEqual({ "Box Code": code, "Box Code Raw Value": code });

    await page.goto("/home");
    await page.getByRole("button", { name: "Scanner", exact: true }).click();
    await expect(page).toHaveURL(`/item/${id}`, { timeout: 30_000 });
  });

  test("a label whose lookup failed is looked up again", async ({ page }) => {
    const code = unique();
    await showBarcode(page, code);
    const headers = await login(page);
    const id = await createItem(page, headers, `retry ${code}`, [{ name: "Box Code", type: "text", textValue: code }]);

    // The connection drops for the first request of the first lookup.
    let dropped = false;
    await page.route(
      url => url.pathname === "/api/v1/entities" && url.searchParams.has("fields"),
      async route => {
        if (dropped) return route.continue();
        dropped = true;
        await route.abort("connectionfailed");
      }
    );

    await page.goto("/home");
    await page.getByRole("button", { name: "Scanner", exact: true }).click();
    await expect(page).toHaveURL(`/item/${id}`, { timeout: 30_000 });
    expect(dropped).toBe(true);
  });

  test("an unknown web address still opens its path", async ({ page }) => {
    await showBarcode(page, "https://elsewhere.example.com/locations");
    await login(page);
    await page.goto("/home");
    await page.getByRole("button", { name: "Scanner", exact: true }).click();
    await expect(page).toHaveURL("/locations", { timeout: 30_000 });
  });
});
