import type { Page } from "@playwright/test";
import { expect, test } from "@playwright/test";
import { setSessionCookies } from "./session";

// The PWA's service worker would answer requests that these tests intercept.
test.use({ serviceWorkers: "block" });
// One at a time: concurrent uploads can make the SQLite test server answer "database is locked".
test.describe.configure({ mode: "default" });

const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
  "base64"
);

declare global {
  interface Window {
    /** How often the page asked for the camera. */
    cameraRequests: number;
  }
}

/** A canvas stands in for the camera. */
function installCamera(mode: "allow" | "deny") {
  window.cameraRequests = 0;
  const getUserMedia = async () => {
    window.cameraRequests++;
    if (mode === "deny") throw new DOMException("Permission denied", "NotAllowedError");

    const canvas = document.createElement("canvas");
    canvas.width = 320;
    canvas.height = 240;
    canvas.style.cssText = "position:fixed;top:0;left:0;opacity:0.01;pointer-events:none;z-index:-1;";
    document.body.appendChild(canvas);
    const context = canvas.getContext("2d")!;
    let frame = 0;
    const paint = () => {
      context.fillStyle = frame++ % 2 ? "#224466" : "#335577";
      context.fillRect(0, 0, canvas.width, canvas.height);
    };
    paint();
    setInterval(paint, 50);
    return canvas.captureStream(30);
  };

  try {
    Object.defineProperty(navigator, "mediaDevices", { configurable: true, get: () => ({ getUserMedia }) });
  } catch {
    navigator.mediaDevices.getUserMedia = getUserMedia;
  }
}

async function login(page: Page) {
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: "demodemo", stayLoggedIn: false },
  });
  expect(response.ok()).toBe(true);
  await setSessionCookies(page, await response.json());
}

const unique = () => `${Date.now()}-${Math.floor(Math.random() * 1e6)}`;

async function makeLocation(page: Page, name: string): Promise<string> {
  const types = (await (await page.request.get("/api/v1/entity-types")).json()) as {
    id: string;
    isLocation: boolean;
  }[];
  const response = await page.request.post("/api/v1/entities", {
    data: {
      name,
      description: "",
      quantity: 1,
      tagIds: [],
      entityTypeId: types.find(t => t.isLocation)!.id,
    },
  });
  expect(response.ok()).toBe(true);
  return ((await response.json()) as { id: string }).id;
}

async function startSession(page: Page, options: { camera?: "allow" | "deny"; followUp?: boolean } = {}) {
  await page.addInitScript(installCamera, options.camera ?? "allow");
  await login(page);
  const run = unique();
  const location = `Shelf ${run}`;
  const base = `Box ${run}`;
  const locationId = await makeLocation(page, location);

  await page.goto("/quick-add");
  await page.getByLabel("Base name").fill(base);
  await page.getByRole("combobox", { name: "Parent Location" }).click();
  await page.getByPlaceholder("Search Locations").fill(location);
  await page.getByRole("option", { name: location }).click();
  await page.getByLabel("Box code (optional)").fill(`code ${run}`);
  if (options.followUp) await page.getByRole("checkbox", { name: /follow-up/ }).click();
  await page.getByRole("button", { name: "Start session" }).click();
  return { run, base, locationId };
}

const shutter = (page: Page) => page.getByRole("button", { name: /^Take photo/ });
const saveButton = (page: Page) => page.getByRole("button", { name: "Save item" });
const nextName = (page: Page) => page.getByTestId("quick-add-next-name");

async function shoot(page: Page, count: number) {
  await shutter(page).click();
  await expect(shutter(page)).toHaveText(`Take photo (${count}/5)`);
}

async function pick(page: Page, count: number) {
  await page
    .getByTestId("quick-add-library")
    .setInputFiles(
      Array.from({ length: count }, (_, i) => ({ name: `pick-${i}.png`, mimeType: "image/png", buffer: PNG }))
    );
}

async function savedItem(page: Page) {
  const href = await page.getByTestId("quick-add-last-saved").getByRole("link").getAttribute("href");
  const response = await page.request.get(`/api/v1/entities/${href!.split("/").pop()}`);
  return (await response.json()) as {
    name: string;
    parent: { id: string };
    tags: { name: string }[];
    fields: { name: string; textValue: string }[];
    attachments: { type: string; primary: boolean }[];
  };
}

/**
 * Every photo sent is either on the item or reported as failed. The SQLite test server
 * can refuse an upload while it writes something else ("database is locked"), which
 * the page has to report rather than lose.
 */
async function expectPhotos(page: Page, sent: number) {
  const item = await savedItem(page);
  const photos = item.attachments.filter(a => a.type === "photo");
  const reported = await page.getByTestId("quick-add-report").getByRole("listitem").count();
  expect(photos.length).toBeGreaterThan(0);
  expect(photos.length + reported).toBe(sent);
  expect(photos.filter(a => a.primary)).toHaveLength(1);
}

/** Drops the next create requests on the floor; returns how many were sent in all. */
async function dropCreates(page: Page, count: number) {
  const sent = { count: 0 };
  await page.route("**/api/v1/entities", route => {
    if (route.request().method() !== "POST") return route.fallback();
    sent.count++;
    return sent.count <= count ? route.abort("connectionreset") : route.fallback();
  });
  return sent;
}

test("catalogs one item after another with the camera left on", async ({ page }) => {
  const { run, base, locationId } = await startSession(page, { followUp: true });

  await expect(nextName(page)).toHaveText(`Next: ${base} 1`);
  await shoot(page, 1);
  await shoot(page, 2);
  await page.getByRole("button", { name: "Use photo 2 as the primary photo" }).click();
  await saveButton(page).click();

  await expect(nextName(page)).toHaveText(`Next: ${base} 2`);
  await expect(shutter(page)).toHaveText("Take photo (0/5)");
  await expect(page.getByTestId("quick-add-last-saved")).toContainText(`${base} 1`);
  const first = await savedItem(page);
  expect(first).toMatchObject({ name: `${base} 1`, parent: { id: locationId } });
  expect(first.fields).toMatchObject([{ name: "Box Code", textValue: `code ${run}` }]);
  expect(first.tags.map(t => t.name)).toEqual(["Quick Add"]);
  await expectPhotos(page, 2);

  await shoot(page, 1);
  await saveButton(page).click();
  await expect(page.getByTestId("quick-add-last-saved")).toContainText(`${base} 2`);
  await expect(nextName(page)).toHaveText(`Next: ${base} 3`);
  expect((await savedItem(page)).tags.map(t => t.name)).toEqual(["Quick Add"]);
  expect(await page.evaluate(() => window.cameraRequests)).toBe(1);

  // The session is still there after a reload.
  await page.reload();
  await expect(nextName(page)).toHaveText(`Next: ${base} 3`);
});

test("shows the location and number that another tab set", async ({ page }) => {
  await startSession(page);
  await page.getByRole("button", { name: "Session settings" }).click();
  const elsewhere = `Other shelf ${unique()}`;
  await makeLocation(page, elsewhere);
  const other = await page.context().newPage();
  await other.goto("/quick-add");

  await other.getByRole("combobox", { name: "Parent Location" }).click();
  await other.getByPlaceholder("Search Locations").fill(elsewhere);
  await other.getByRole("option", { name: elsewhere }).click();
  await other.getByLabel("Next number").fill("7");

  await expect(page.getByRole("combobox", { name: "Parent Location" })).toContainText(elsewhere);
  await expect(page.getByLabel("Next number")).toHaveValue("7");
});

test("works from the photo library when the camera is denied", async ({ page }) => {
  const { base } = await startSession(page, { camera: "deny" });

  await expect(page.getByText("Camera permission was denied.")).toBeVisible();
  await expect(shutter(page)).toBeDisabled();
  await expect(saveButton(page)).toBeDisabled();
  await pick(page, 6);
  await expect(shutter(page)).toHaveText("Take photo (5/5)");
  await page.getByRole("button", { name: "Delete photo 1" }).click();
  await saveButton(page).click();

  await expect(nextName(page)).toHaveText(`Next: ${base} 2`);
  await expectPhotos(page, 4);
});

test("never retries an unconfirmed create, and asks the user to check", async ({ page }) => {
  const { base } = await startSession(page);
  const sent = await dropCreates(page, 2);
  const notice = page.getByTestId("quick-add-unresolved");

  await shoot(page, 1);
  await saveButton(page).click();
  await expect(notice).toContainText(`${base} 1 may or may not have been created`);
  await expect(saveButton(page)).toBeDisabled();
  await expect(shutter(page)).toBeDisabled();
  expect(sent.count).toBe(1);

  await notice.getByRole("button", { name: /It does not exist/ }).click();
  await expect(shutter(page)).toHaveText("Take photo (1/5)");
  await saveButton(page).click();
  await expect(notice).toBeVisible();
  expect(sent.count).toBe(2);

  // The warning outlives the page.
  page.on("dialog", dialog => dialog.accept());
  await page.reload();
  await expect(notice).toContainText(`${base} 1`);
  await notice.getByRole("button", { name: /It exists/ }).click();
  await expect(notice).toBeHidden();
  // The photos went with the reload, so there is nothing left to offer.
  await expect(page.getByTestId("quick-add-report")).toBeHidden();
  await expect(nextName(page)).toHaveText(`Next: ${base} 2`);
  expect(sent.count).toBe(2);
});

test("keeps the photos of an unconfirmed item for download", async ({ page }) => {
  await startSession(page);
  await dropCreates(page, 1);

  await shoot(page, 1);
  await saveButton(page).click();
  await page
    .getByTestId("quick-add-unresolved")
    .getByRole("button", { name: /It exists/ })
    .click();

  const report = page.getByTestId("quick-add-report");
  await expect(report.getByRole("link", { name: "Download" })).toHaveCount(1);
  await expect(shutter(page)).toHaveText("Take photo (0/5)");
});

test("counts a clipboard read that is still waiting as a photo on its way", async ({ page }) => {
  await page.addInitScript(png => {
    let release!: () => void;
    const released = new Promise<void>(resolve => (release = resolve));
    Object.assign(window, { releaseClipboard: () => release() });
    const blob = new Blob([Uint8Array.from(atob(png), c => c.charCodeAt(0))], { type: "image/png" });
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      get: () => ({
        read: async () => {
          await released;
          return [{ types: ["image/png"], getType: async () => blob }];
        },
      }),
    });
  }, PNG.toString("base64"));
  const { base } = await startSession(page);

  await shoot(page, 1);
  await page.getByTestId("paste-image-button").click();
  await expect(saveButton(page)).toBeDisabled();
  await page.evaluate(() => (window as unknown as { releaseClipboard: () => void }).releaseClipboard());
  await expect(shutter(page)).toHaveText("Take photo (2/5)");
  await saveButton(page).click();

  await expect(nextName(page)).toHaveText(`Next: ${base} 2`);
  await expectPhotos(page, 2);
});

test("keeps the item and reports the photos that failed", async ({ page }) => {
  const { base } = await startSession(page);
  let uploads = 0;
  await page.route("**/api/v1/entities/*/attachments", route =>
    ++uploads === 1 ? route.fulfill({ status: 500, contentType: "application/json", body: "{}" }) : route.fallback()
  );

  await shoot(page, 1);
  await shoot(page, 2);
  await saveButton(page).click();

  const report = page.getByTestId("quick-add-report");
  await expect(report).toContainText(`${base} 1 was created`);
  await expect(report.getByRole("link", { name: "Download" })).toHaveCount(1);
  await expect(nextName(page)).toHaveText(`Next: ${base} 2`);
  const item = await savedItem(page);
  expect(item.attachments.filter(a => a.type === "photo")).toMatchObject([{ primary: true }]);

  await report.getByRole("link", { name: "Open item" }).click();
  await expect(page).toHaveURL(/\/item\//);
  await page.goBack();
  await expect(report.getByRole("link", { name: "Download" })).toBeVisible();
  await report.getByRole("button", { name: "Dismiss" }).click();
  await expect(report).toBeHidden();
});

test("is reached from the create menu on a phone", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page);
  await page.goto("/home");
  await page.waitForLoadState("networkidle");

  const menu = page.getByRole("dialog");
  await page.getByRole("button", { name: "Toggle Sidebar" }).first().click();
  await menu.getByRole("button", { name: "Create" }).click();
  await page.getByRole("menuitem", { name: "Quick Add" }).click();

  await expect(page).toHaveURL("/quick-add");
  await expect(page.getByRole("heading", { name: "Quick Add" })).toBeVisible();
  await expect(menu).toBeHidden();
});
