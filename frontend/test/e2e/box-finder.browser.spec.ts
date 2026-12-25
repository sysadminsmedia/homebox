import { expect, test, type Page } from "@playwright/test";
import { BarcodeFormat, EncodeHintType, QRCodeWriter } from "@zxing/library";
import { setSessionCookies } from "./session";

// Requests the service worker makes are out of reach of page.route.
test.use({ serviceWorkers: "block" });

/** Modules of a QR code, one cell per module. */
function qrModules(text: string): boolean[][] {
  // ZXing 0.21 cannot read back its own level-H QR output, so M.
  const hints = new Map<EncodeHintType, string | number>([
    [EncodeHintType.ERROR_CORRECTION, "M"],
    [EncodeHintType.MARGIN, 4],
  ]);
  const matrix = new QRCodeWriter().encode(text, BarcodeFormat.QR_CODE, 0, 0, hints);
  return Array.from({ length: matrix.getHeight() }, (_, y) =>
    Array.from({ length: matrix.getWidth() }, (_, x) => matrix.get(x, y))
  );
}

/** A canvas stands in for the camera and shows whatever `window.__showQr` was given. */
function installCamera() {
  let modules: boolean[][] | null = null;
  (window as unknown as { __showQr: (m: boolean[][]) => void }).__showQr = m => (modules = m);

  const getUserMedia = async () => {
    const canvas = document.createElement("canvas");
    canvas.width = 480;
    canvas.height = 480;
    canvas.style.cssText = "position:fixed;top:0;left:0;opacity:0.01;pointer-events:none;z-index:-1;";
    document.body.appendChild(canvas);
    const context = canvas.getContext("2d", { alpha: false })!;
    setInterval(() => {
      context.fillStyle = Math.floor(performance.now() / 80) % 2 ? "#f3f3f3" : "#ffffff";
      context.fillRect(0, 0, 480, 480);
      if (!modules) return;
      const scale = Math.floor(400 / modules.length);
      const offset = Math.floor((480 - scale * modules.length) / 2);
      context.fillStyle = "#000000";
      modules.forEach((row, y) =>
        row.forEach((on, x) => on && context.fillRect(offset + x * scale, offset + y * scale, scale, scale))
      );
    }, 50);
    return canvas.captureStream(30);
  };

  Object.defineProperty(navigator, "mediaDevices", {
    configurable: true,
    value: { getUserMedia, enumerateDevices: async () => [] },
  });
}

async function login(page: Page) {
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: "demodemo", stayLoggedIn: false },
  });
  expect(response.ok()).toBe(true);
  const session = await response.json();
  await setSessionCookies(page, session);
  return { Authorization: `Bearer ${String(session.token).replace(/^Bearer /, "")}` };
}

async function inventory(page: Page, headers: Record<string, string>) {
  const run = Date.now().toString(36) + Math.random().toString(36).slice(2, 6);
  const types: { id: string; isLocation: boolean }[] = await (
    await page.request.get("/api/v1/entity-types", { headers })
  ).json();
  const create = async (data: Record<string, unknown>): Promise<string> => {
    const response = await page.request.post("/api/v1/entities", { headers, data });
    expect(response.ok()).toBe(true);
    return (await response.json()).id;
  };
  const locationName = `Finder shelf ${run}`;
  const itemName = `Finder drill ${run}`;
  const locationId = await create({
    name: locationName,
    description: "",
    quantity: 1,
    entityTypeId: types.find(t => t.isLocation)!.id,
  });
  const itemId = await create({ name: itemName, description: "", quantity: 1, parentId: locationId });
  return { locationId, locationName, itemId, itemName };
}

const show = (page: Page, text: string) =>
  page.evaluate(m => (window as unknown as { __showQr: (m: boolean[][]) => void }).__showQr(m), qrModules(text));

test("finds a location's label and lists what is inside", async ({ page, baseURL }) => {
  await page.addInitScript(installCamera);
  const errors: Error[] = [];
  page.on("pageerror", error => errors.push(error));
  const headers = await login(page);
  const { locationId, locationName, itemId, itemName } = await inventory(page, headers);

  await page.goto(`/location/${locationId}`);
  await page.getByRole("link", { name: "Find box" }).click();
  await expect(page.getByTestId("box-finder-target")).toContainText(locationName);
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera");

  // Another label is read but is not a match.
  await show(page, "SOMETHING-ELSE");
  await expect(page.getByTestId("box-finder-status")).toContainText("Checked 1 other label", { timeout: 15_000 });

  await show(page, `${new URL(baseURL!).origin}/location/${locationId}`);
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", { timeout: 15_000 });
  const item = page.getByRole("link", { name: itemName });
  await expect(item).toBeVisible();

  await item.click();
  await expect(page).toHaveURL(`/item/${itemId}`);
  expect(errors).toEqual([]);
});

// The case of iOS Safari, plus a phone that cannot fetch the WASM detector.
test("works without vibration, torch or the WASM detector", async ({ page }) => {
  await page.addInitScript(installCamera);
  await page.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "vibrate", { configurable: true, value: undefined });
    Object.defineProperty(MediaStreamTrack.prototype, "getCapabilities", { configurable: true, value: undefined });
  });
  await page.context().route(/jsdelivr\.net/, route => route.abort());
  const errors: Error[] = [];
  page.on("pageerror", error => errors.push(error));
  const headers = await login(page);
  const { itemId, locationId, itemName } = await inventory(page, headers);

  await page.goto(`/box-finder?item=${itemId}`);
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera", { timeout: 15_000 });

  await page.getByRole("button", { name: "Feedback settings" }).click();
  await expect(page.getByText("This browser does not support vibration.")).toBeVisible();
  await expect(page.getByText(/does not let a web app control the flashlight/)).toBeVisible();
  await page.getByRole("button", { name: "Test" }).first().click();
  await page.getByRole("button", { name: "Close" }).click();

  // An item's finder looks for the place it is in; a bare UUID is a label too.
  await show(page, locationId);
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", { timeout: 20_000 });
  await expect(page.getByRole("link", { name: itemName })).toBeVisible();
  expect(errors).toEqual([]);
});

test("an item's Box Code is what its detail page looks for", async ({ page }) => {
  await page.addInitScript(installCamera);
  const headers = await login(page);
  const { locationId } = await inventory(page, headers);
  const code = `BOX-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`.toUpperCase();
  const name = `Finder saw ${code}`;
  const response = await page.request.post("/api/v1/entities", {
    headers,
    data: {
      name,
      description: "",
      quantity: 1,
      parentId: locationId,
      fields: [{ name: "Box Code", type: "text", textValue: code, numberValue: 0, booleanValue: false }],
    },
  });
  expect(response.ok()).toBe(true);
  const { id } = await response.json();

  await page.goto(`/box-finder?item=${id}`);
  await expect(page.getByTestId("box-finder-target")).toContainText(`Box Code ${code}`);
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera", { timeout: 15_000 });
  await show(page, code.toLowerCase());
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", { timeout: 15_000 });
  await expect(page.getByRole("link", { name })).toBeVisible();
});

test("a dismissed target picker can be opened again", async ({ page }) => {
  await page.addInitScript(installCamera);
  await login(page);

  await page.goto("/box-finder");
  await expect(page.getByRole("heading", { name: "What are you looking for?" })).toBeVisible();
  await page.getByRole("button", { name: "Close" }).click();
  await page.getByRole("button", { name: "Choose target" }).click();
  await expect(page.getByRole("heading", { name: "What are you looking for?" })).toBeVisible();
});

test("an item that cannot be loaded does not claim to be scanning for it", async ({ page }) => {
  await page.addInitScript(installCamera);
  await login(page);

  await page.goto("/box-finder?item=00000000-0000-0000-0000-000000000000");
  await expect(page.getByRole("alert")).toContainText("Could not load the target.");
  await expect(page.getByRole("alert")).not.toContainText("still matches");
  await expect(page.getByTestId("box-finder-status")).toHaveText("");
});
