import { expect, test, type Page } from "@playwright/test";
import type { WriteInputBarcodeFormat } from "zxing-wasm/writer";
import { renderBarcode, type RasterBarcode } from "./barcode";
import { setSessionCookies } from "./session";

// Requests the service worker makes are out of reach of page.route.
test.use({ serviceWorkers: "block" });

/** A canvas stands in for the camera and shows whatever `window.__showBarcode` was given. */
function installCamera() {
  let sprite: HTMLCanvasElement | null = null;
  let angle = 0;
  (window as unknown as { __showBarcode: (b: (RasterBarcode & { angle?: number }) | null) => void }).__showBarcode =
    b => {
      if (!b) {
        sprite = null;
        return;
      }
      const off = document.createElement("canvas");
      off.width = b.width;
      off.height = b.height;
      const ctx = off.getContext("2d")!;
      const img = ctx.createImageData(b.width, b.height);
      for (let i = 0; i < b.pixels.length; i++) {
        const v = b.pixels[i]!;
        img.data[i * 4] = v;
        img.data[i * 4 + 1] = v;
        img.data[i * 4 + 2] = v;
        img.data[i * 4 + 3] = 255;
      }
      ctx.putImageData(img, 0, 0);
      sprite = off;
      angle = b.angle ?? 0;
    };

  const getUserMedia = async () => {
    const canvas = document.createElement("canvas");
    canvas.width = 640;
    canvas.height = 480;
    canvas.style.cssText = "position:fixed;top:0;left:0;opacity:0.01;pointer-events:none;z-index:-1;";
    document.body.appendChild(canvas);
    const context = canvas.getContext("2d", { alpha: false })!;
    setInterval(() => {
      context.fillStyle = sprite ? "#ffffff" : Math.floor(performance.now() / 80) % 2 ? "#f3f3f3" : "#ffffff";
      context.fillRect(0, 0, canvas.width, canvas.height);
      if (!sprite) return;
      const maxW = canvas.width - 80;
      const maxH = canvas.height - 80;
      const ratio = Math.min(maxW / sprite.width, maxH / sprite.height);
      const scale = ratio >= 1 ? Math.floor(ratio) : ratio;
      const drawW = Math.round(sprite.width * scale);
      const drawH = Math.round(sprite.height * scale);
      const ox = Math.floor((canvas.width - drawW) / 2);
      const oy = Math.floor((canvas.height - drawH) / 2);
      context.imageSmoothingEnabled = false;
      context.save();
      context.translate(canvas.width / 2, canvas.height / 2);
      context.rotate((angle * Math.PI) / 180);
      context.drawImage(sprite, ox - canvas.width / 2, oy - canvas.height / 2, drawW, drawH);
      context.restore();
      // A changing corner pixel keeps the captured stream producing frames.
      context.fillStyle = Math.floor(performance.now() / 80) % 2 ? "#000000" : "#ffffff";
      context.fillRect(0, 0, 1, 1);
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

async function show(page: Page, text: string, format: WriteInputBarcodeFormat = "QRCode") {
  const raster = await renderBarcode(text, format);
  await page.evaluate(
    b => (window as unknown as { __showBarcode: (m: RasterBarcode) => void }).__showBarcode(b),
    raster
  );
}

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

test("finds a box labeled with Code 128 and DataMatrix barcodes", async ({ page }) => {
  await page.addInitScript(installCamera);
  const errors: Error[] = [];
  page.on("pageerror", error => errors.push(error));
  const headers = await login(page);
  const { locationId } = await inventory(page, headers);
  const code = `C128-${Date.now().toString(36)}`.toUpperCase();
  const name = `Finder tape ${code}`;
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
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera", { timeout: 15_000 });

  // A different Code 128 label counts as a checked non-match.
  await show(page, "OTHER-128", "Code128");
  await expect(page.getByTestId("box-finder-status")).toContainText("Checked 1 other label", { timeout: 15_000 });

  // Target Code 128 label matches.
  await show(page, code, "Code128");
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", { timeout: 15_000 });
  await expect(page.getByRole("link", { name })).toBeVisible();

  // Also works with DataMatrix on a fresh visit.
  await page.goto(`/box-finder?code=${code}`);
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera", { timeout: 15_000 });
  await show(page, code, "DataMatrix");
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", { timeout: 15_000 });
  expect(errors).toEqual([]);
});

test("finds a short Code 128 tape label held at an angle", async ({ page }) => {
  await page.addInitScript(installCamera);
  const headers = await login(page);
  const { locationId } = await inventory(page, headers);
  const response = await page.request.get(`/api/v1/entities/${locationId}`, {
    headers,
  });
  expect(response.ok()).toBe(true);
  const { assetId: code } = await response.json();
  await page.goto(`/box-finder?location=${locationId}`);
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera");
  const symbol = await renderBarcode(code, "Code128");
  const width = 448;
  const height = 34;
  const pixels = Array.from(
    { length: width * height },
    (_, i) =>
      symbol.pixels[Math.floor(symbol.height / 2) * symbol.width + Math.floor(((i % width) * symbol.width) / width)]!
  );
  await page.evaluate(
    b =>
      (
        window as unknown as {
          __showBarcode: (m: RasterBarcode & { angle: number }) => void;
        }
      ).__showBarcode(b),
    { width, height, pixels, angle: 11 }
  );
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", {
    timeout: 20_000,
  });
});

// Self-hosted WASM must make zero CDN requests and work without vibration or torch.
test("works without vibration, torch or external CDN access", async ({ page }) => {
  await page.addInitScript(installCamera);
  await page.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "vibrate", { configurable: true, value: undefined });
    Object.defineProperty(MediaStreamTrack.prototype, "getCapabilities", { configurable: true, value: undefined });
  });
  const cdnRequests: string[] = [];
  await page.context().route(/jsdelivr\.net/, route => {
    cdnRequests.push(route.request().url());
    return route.abort();
  });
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

  await show(page, locationId);
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", { timeout: 20_000 });
  await expect(page.getByRole("link", { name: itemName })).toBeVisible();
  expect(cdnRequests).toEqual([]);
  expect(errors).toEqual([]);
});

test("falls back to ImageData frame capture when createImageBitmap is unavailable", async ({ page }) => {
  await page.addInitScript(installCamera);
  await page.addInitScript(() => {
    Object.defineProperty(window, "createImageBitmap", { configurable: true, value: undefined });
  });
  const errors: Error[] = [];
  page.on("pageerror", error => errors.push(error));
  const headers = await login(page);
  const { locationId, itemName } = await inventory(page, headers);

  await page.goto(`/box-finder?location=${locationId}`);
  await expect(page.getByTestId("box-finder-status")).toContainText("Pan the camera", { timeout: 15_000 });
  await show(page, locationId, "Code128");
  await expect(page.getByTestId("box-finder-status")).toContainText("Found", { timeout: 15_000 });
  await expect(page.getByRole("link", { name: itemName })).toBeVisible();
  expect(errors).toEqual([]);
});

test("shows an error instead of hanging when the local WASM binary cannot load", async ({ page }) => {
  await page.addInitScript(installCamera);
  await page.context().route(/zxing_reader.*\.wasm/, route => route.abort());
  const headers = await login(page);
  const { locationId } = await inventory(page, headers);

  await page.goto(`/box-finder?location=${locationId}`);
  await expect(page.getByRole("alert")).toContainText("An error occurred while scanning", { timeout: 15_000 });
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
