import type { APIRequestContext, Page } from "@playwright/test";
import { expect, test } from "@playwright/test";

/** One second of 16x16 red VP8, which every test browser can play. */
const WEBM = Buffer.from(
  "GkXfo59ChoEBQveBAULygQRC84EIQoKEd2VibUKHgQJChYECGFOAZwEAAAAAAAJvEU2bdLpNu4tTq4QVSalmU6yBoU27i1OrhBZUrmtTrIHYTbuMU6uEElTDZ1OsggE0TbuMU6uEHFO7a1OsggJZ7AEAAAAAAABZAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAVSalmsirXsYMPQkBNgI1MYXZmNjMuMTYuMTAwV0GNTGF2ZjYzLjE2LjEwMESJiECPQAAAAAAAFlSua9euAQAAAAAAAE7XgQFzxYjRfBbPl9Y6apyBACK1nIN1bmSIgQCGhVZfVlA4g4EBI+ODhAvrwgDgkLCBELqBEJqBAlWwhFW5gQFV7oEA7AEAAAAAAAACAAASVMNn/HNzoGPAgGfImkWjh0VOQ09ERVJEh41MYXZmNjMuMTYuMTAwc3PWY8CLY8WI0XwWz5fWOmpnyKFFo4dFTkNPREVSRIeUTGF2YzYzLjI0LjEwMCBsaWJ2cHhnyKFFo4hEVVJBVElPTkSHkzAwOjAwOjAxLjAwMDAwMDAwMAAfQ7Z1QJ7ngQCjvYEAAIDwAgCdASoQABAAAEcIhYWIhYSIAgICdaoD+AP6Ag1NGAD+/W7z/+OZNzDE/45t//FhPA4oyP/xUQCjlYEAyACxAQABEBAAGAAYWC/0AAgAAKOVgQGQALEBAAEQEAAYABhYL/QACAAAo5WBAlgAsQEAARAQABgAGFgv9AAIAACjlYEDIACxAQABEBAAGAAYWC/0AAgAABxTu2uRu4+zgQC3iveBAfGCAbXwgQM=",
  "base64"
);

const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhWpEfQAAAABJRU5ErkJggg==",
  "base64"
);

const video = (name = "clip.webm", buffer = WEBM) => ({
  name,
  mimeType: "video/webm",
  buffer,
});

type Fixture = {
  token: string;
  attachmentToken: string;
  locationId: string;
  itemId: string;
};
type Attachment = { title: string; type: string; mimeType: string; id: string };

// The demo account the e2e server seeds (HBOX_DEMO). Registering throwaway users instead
// would push the suite over the registration rate limit.
const EMAIL = "demo@example.com";
const PASSWORD = "demodemo";

let workerUser: Pick<Fixture, "token" | "attachmentToken"> | undefined;

async function api(request: APIRequestContext, token: string, method: "get" | "post", path: string, body?: unknown) {
  const response = await request[method](`/api/v1${path}`, {
    headers: token ? { Authorization: token } : {},
    ...(body === undefined ? {} : { data: body }),
  });

  expect(response.ok(), `${method.toUpperCase()} ${path} -> ${response.status()} ${await response.text()}`).toBe(true);

  return response.status() === 204 ? null : response.json();
}

async function seed(request: APIRequestContext): Promise<Fixture> {
  workerUser ??= (await api(request, "", "post", "/users/login", {
    username: EMAIL,
    password: PASSWORD,
    stayLoggedIn: false,
  })) as Pick<Fixture, "token" | "attachmentToken">;
  const { token } = workerUser;

  const entityTypes = await api(request, token, "get", "/entity-types");
  const typeId = (isLocation: boolean) =>
    (entityTypes.items ?? entityTypes).find((type: { isLocation: boolean }) => type.isLocation === isLocation).id;
  const entity = (name: string, isLocation: boolean, parentId?: string) =>
    api(request, token, "post", "/entities", {
      name,
      description: "",
      quantity: 1,
      tagIds: [],
      parentId,
      entityTypeId: typeId(isLocation),
    });

  const location = await entity("Media Test Location", true);
  const item = await entity("Media Test Item", false, location.id);

  return { ...workerUser, locationId: location.id, itemId: item.id };
}

async function attachmentsOf(request: APIRequestContext, fixture: Fixture): Promise<Attachment[]> {
  return (await api(request, fixture.token, "get", `/entities/${fixture.itemId}`)).attachments;
}

async function login(page: Page, fixture: Fixture) {
  await page.goto("/home");
  await expect(page).toHaveURL("/");
  await page.fill("input[type='text']", EMAIL);
  await page.fill("input[type='password']", PASSWORD);
  await page.click("button[type='submit']");
  await expect(page).toHaveURL("/home");

  // WebKit rejects the backend's Domain=localhost cookies; see paste-image.browser.spec.ts.
  const origin = new URL(page.url()).origin;
  await page.goto("about:blank");
  const cookie = (name: string, value: string, httpOnly: boolean) => ({
    name,
    value,
    url: origin,
    httpOnly,
    sameSite: "Lax" as const,
  });
  await page
    .context()
    .addCookies([
      cookie("hb.auth.token", fixture.token.replace(/^Bearer /, ""), true),
      cookie("hb.auth.remember", "false", true),
      cookie("hb.auth.session", "true", false),
      cookie("hb.auth.attachment_token", fixture.attachmentToken, false),
    ]);
  await page.goto("/home");
  await expect(page).toHaveURL("/home");
  await page.waitForLoadState("networkidle");
}

// Concurrent attachment writes hit SQLITE_BUSY against a sqlite backend.
test.describe.configure({ mode: "serial" });

test.use({ viewport: { width: 390, height: 844 } });

test.describe("mobile media", () => {
  test("previews, uploads, plays and deletes a video from the item page", async ({ page, request }) => {
    const fixture = await seed(request);
    await login(page, fixture);
    await page.goto(`/item/${fixture.itemId}`);

    await page.getByRole("button", { name: "Record Video" }).click();
    const dialog = page.getByRole("dialog", { name: "Record or upload video" });
    await expect(dialog.getByText("Server upload limit: 10 MB.")).toBeVisible();
    await page.getByTestId("record-video-input").setInputFiles(video());
    await expect(dialog.getByText(/clip\.webm .* 0:01/)).toBeVisible();

    // A stray Escape must not discard the clip.
    await page.keyboard.press("Escape");
    await expect(dialog).toBeVisible();

    await dialog.getByRole("button", { name: "Upload", exact: true }).click();
    await expect(dialog).toBeHidden();

    await page.getByRole("button", { name: "View video" }).click();
    const player = page.getByRole("dialog", { name: "clip.webm" });
    // A busy machine can take a while to start a media pipeline.
    await expect
      .poll(() => player.locator("video").evaluate((v: HTMLVideoElement) => v.duration), { timeout: 15_000 })
      .toBeGreaterThan(0);

    const [attachment] = await attachmentsOf(request, fixture);
    expect(attachment).toMatchObject({
      type: "attachment",
      mimeType: "video/webm",
    });
    const ranged = await request.get(
      `/api/v1/entities/${fixture.itemId}/attachments/${attachment!.id}?access_token=${fixture.attachmentToken}`,
      { headers: { Range: "bytes=0-9" } }
    );
    expect(ranged.status()).toBe(206);
    expect(ranged.headers()["content-type"]).toBe("video/webm");

    await player.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("button", { name: "Confirm" }).click();
    await expect(player).toBeHidden();
    await expect(page.getByRole("button", { name: "View video" })).toHaveCount(0);
  });

  test("refuses videos that are too long or too large", async ({ page, request }) => {
    await page.addInitScript(() => {
      Object.defineProperty(HTMLMediaElement.prototype, "duration", {
        get: () => 400,
      });
    });
    const fixture = await seed(request);
    await login(page, fixture);
    await page.goto(`/item/${fixture.itemId}`);

    await page.getByRole("button", { name: "Record Video" }).click();
    const dialog = page.getByRole("dialog", { name: "Record or upload video" });
    const upload = dialog.getByRole("button", { name: "Upload", exact: true });

    await page.getByTestId("choose-video-input").setInputFiles(video("long.webm"));
    await expect(dialog.getByText("longer than 5 minutes")).toBeVisible();
    await expect(upload).toBeDisabled();

    // Only Discard may drop a held clip, and it leaves the dialog open for the next.
    await expect(dialog.getByRole("button", { name: "Record with camera" })).toBeDisabled();
    await expect(dialog.getByRole("button", { name: "Choose video" })).toBeDisabled();
    await dialog.getByRole("button", { name: "Discard" }).click();

    await page.getByTestId("choose-video-input").setInputFiles(video("big.webm", Buffer.alloc(12 * 1024 * 1024)));
    await expect(dialog.getByText("larger than the server's 10 MB upload limit")).toBeVisible();
    await expect(upload).toBeDisabled();

    await dialog.getByRole("button", { name: "Discard" }).click();
    await dialog.getByRole("button", { name: "Close" }).click();
    await expect(dialog).toBeHidden();
    expect(await attachmentsOf(request, fixture)).toHaveLength(0);
  });

  test("adds a photo from the item page", async ({ page, request }) => {
    const fixture = await seed(request);
    await login(page, fixture);
    await page.goto(`/item/${fixture.itemId}`);

    await page.getByTestId("add-photo-input").setInputFiles({ name: "image.png", mimeType: "image/png", buffer: PNG });

    // Attached, not visible: Firefox leaves a lazy image without a size until it loads.
    await expect(page.getByRole("img", { name: "Photo" })).toHaveCount(1);
    expect(await attachmentsOf(request, fixture)).toMatchObject([{ type: "photo" }]);
  });

  test("uploads several files under one category from the edit page", async ({ page, request }) => {
    const fixture = await seed(request);
    await login(page, fixture);
    await page.goto(`/item/${fixture.itemId}/edit`);

    await page.getByRole("combobox", { name: "Attachment category" }).click();
    await page.getByRole("option", { name: "Receipt" }).click();
    await page.getByTestId("attach-file-input").setInputFiles([
      { name: "first.txt", mimeType: "text/plain", buffer: Buffer.from("one") },
      { name: "second.png", mimeType: "image/png", buffer: PNG },
    ]);

    await expect(page.getByRole("listitem").filter({ hasText: "first.txt" })).toContainText("Receipt");
    await expect(page.getByRole("listitem").filter({ hasText: "second.png" })).toContainText("Receipt");
    expect((await attachmentsOf(request, fixture)).map(a => a.type)).toEqual(["receipt", "receipt"]);
  });

  test("deletes a video from the location page's viewer", async ({ page, request }) => {
    const fixture = await seed(request);
    const response = await request.post(`/api/v1/entities/${fixture.locationId}/attachments`, {
      headers: { Authorization: fixture.token },
      multipart: { file: video(), name: "clip.webm" },
    });
    expect(response.ok()).toBe(true);
    await login(page, fixture);
    await page.goto(`/location/${fixture.locationId}`);

    await page.getByRole("button", { name: "View video" }).click();
    const player = page.getByRole("dialog", { name: "clip.webm" });
    await player.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("button", { name: "Confirm" }).click();

    await expect(player).toBeHidden();
    await expect(page.getByRole("button", { name: "View video" })).toHaveCount(0);
  });

  test("keeps the edit page's attachment actions clear of the text on a phone", async ({ page, request }) => {
    const fixture = await seed(request);
    const name = "a-rather-long-recording-name-from-a-phone-2026-12-24.webm";
    const response = await request.post(`/api/v1/entities/${fixture.itemId}/attachments`, {
      headers: { Authorization: fixture.token },
      multipart: { file: video(name), name },
    });
    expect(response.ok()).toBe(true);
    await login(page, fixture);
    await page.goto(`/item/${fixture.itemId}/edit`);

    const row = page.getByRole("listitem").filter({ hasText: name });
    const view = row.getByRole("button", { name: "View video" });
    const viewBox = (await view.boundingBox())!;
    for (const text of [row.getByText(name), row.getByText("Attachment", { exact: true })]) {
      const box = (await text.boundingBox())!;
      const apart = box.y + box.height <= viewBox.y || box.x + box.width <= viewBox.x;
      expect(apart).toBe(true);
    }
    const editBox = (await row.getByRole("button", { name: "Edit" }).boundingBox())!;
    expect(editBox.x + editBox.width).toBeLessThanOrEqual(390);

    await view.click();
    const player = page.getByRole("dialog", { name });
    const playerBox = (await player.boundingBox())!;
    expect(playerBox.x).toBeGreaterThanOrEqual(0);
    expect(playerBox.x + playerBox.width).toBeLessThanOrEqual(390);
  });

  test("does not reopen a dialog left open when navigating back", async ({ page, request }) => {
    const fixture = await seed(request);
    await login(page, fixture);
    await page.goto(`/item/${fixture.itemId}`);
    const dialog = page.getByRole("dialog", { name: "Record or upload video" });
    await page.getByRole("button", { name: "Record Video" }).click();
    await expect(dialog).toBeVisible();

    await page.goBack();
    await expect(page).toHaveURL("/home");
    await page.goForward();

    await expect(page.getByRole("button", { name: "Record Video" })).toBeVisible();
    await expect(dialog).toBeHidden();
  });

  test("updates the details tab after a viewer opened on the edit tab deletes", async ({ page, request }) => {
    const fixture = await seed(request);
    const response = await request.post(`/api/v1/entities/${fixture.itemId}/attachments`, {
      headers: { Authorization: fixture.token },
      multipart: { file: video(), name: "clip.webm" },
    });
    expect(response.ok()).toBe(true);
    await login(page, fixture);
    await page.goto(`/item/${fixture.itemId}`);
    await page.getByRole("link", { name: "Edit", exact: true }).click();
    await page
      .getByRole("listitem")
      .filter({ hasText: "clip.webm" })
      .getByRole("button", { name: "View video" })
      .click();
    const player = page.getByRole("dialog", { name: "clip.webm" });
    await expect(player).toBeVisible();

    await page.goBack();
    await expect(page).toHaveURL(`/item/${fixture.itemId}`);
    await player.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("button", { name: "Confirm" }).click();

    await expect(player).toBeHidden();
    await expect(page.getByRole("button", { name: "View video" })).toHaveCount(0);
  });

  test.describe("with requests intercepted", () => {
    // WebKit does not let page.route see requests from a page with a service worker.
    test.use({ serviceWorkers: "block" });

    test("keeps a video whose delete was answered by something else", async ({ page, request }) => {
      const fixture = await seed(request);
      const response = await request.post(`/api/v1/entities/${fixture.itemId}/attachments`, {
        headers: { Authorization: fixture.token },
        multipart: { file: video(), name: "clip.webm" },
      });
      expect(response.ok()).toBe(true);
      await login(page, fixture);
      await page.goto(`/item/${fixture.itemId}`);
      await page.route(/\/attachments\//, route =>
        route.request().method() === "DELETE"
          ? route.fulfill({
              status: 200,
              contentType: "text/html",
              body: "<p>Sign in</p>",
            })
          : route.fallback()
      );

      await page.getByRole("button", { name: "View video" }).click();
      const player = page.getByRole("dialog", { name: "clip.webm" });
      await player.getByRole("button", { name: "Delete" }).click();
      await page.getByRole("button", { name: "Confirm" }).click();

      await expect(page.getByText("Failed to delete attachment")).toBeVisible();
      await expect(player).toBeVisible();
      await expect(page.getByRole("button", { name: "View video", includeHidden: true })).toHaveCount(1);
    });

    test("keeps Save usable when the connection drops after an upload", async ({ page, request }) => {
      const fixture = await seed(request);
      await login(page, fixture);
      await page.goto(`/item/${fixture.itemId}/edit`);
      const isSave = (url: URL) => url.pathname.endsWith(`/entities/${fixture.itemId}`);
      await page.route(isSave, route => (route.request().method() === "PUT" ? route.abort() : route.fallback()));

      await page.getByTestId("attach-file-input").setInputFiles(video());

      await expect(page.getByText("Failed to save item")).toBeVisible();
      await expect(page.getByRole("button", { name: "Save", exact: true })).toBeEnabled();
    });

    test("does not bring back a file deleted while the rest of its batch uploads", async ({ page, request }) => {
      const fixture = await seed(request);
      await login(page, fixture);
      await page.goto(`/item/${fixture.itemId}`);

      // Hold the second upload until the first file has been deleted.
      let release = () => {};
      const held = new Promise<void>(resolve => (release = resolve));
      let uploads = 0;
      await page.route(/\/attachments$/, async route => {
        if (++uploads === 2) await held;
        await route.fallback();
      });
      await page.getByTestId("attach-file-input").setInputFiles([video("first.webm"), video("second.webm")]);
      await expect(page.getByText("Uploading 2 of 2")).toBeVisible();

      await page.getByRole("link", { name: "Edit", exact: true }).click();
      const first = page.getByRole("listitem").filter({ hasText: "first.webm" });
      await first.getByRole("button", { name: "Delete" }).click();
      await page.getByRole("button", { name: "Confirm" }).click();
      await expect(first).toHaveCount(0);
      release();

      await expect(page.getByRole("listitem").filter({ hasText: "second.webm" })).toBeVisible();
      await expect(first).toHaveCount(0);
    });

    test("keeps a file stored while the detail page was refreshing", async ({ page, request }) => {
      const fixture = await seed(request);
      await login(page, fixture);
      await page.goto(`/item/${fixture.itemId}`);

      let releaseUpload = () => {};
      const uploadHeld = new Promise<void>(resolve => (releaseUpload = resolve));
      await page.route(/\/attachments$/, async route => {
        await uploadHeld;
        await route.fallback();
      });
      await page.getByTestId("attach-file-input").setInputFiles(video());
      const editLoaded = page.waitForResponse(r => new URL(r.url()).pathname.endsWith(`/entities/${fixture.itemId}`));
      await page.getByRole("link", { name: "Edit", exact: true }).click();
      await editLoaded;

      // The refresh on leaving the edit tab: answered before the upload, delivered after it.
      const patched = await request.patch(`/api/v1/entities/${fixture.itemId}`, {
        headers: { Authorization: fixture.token },
        data: { id: fixture.itemId, quantity: 7 },
      });
      expect(patched.ok()).toBe(true);
      let releaseRefresh = () => {};
      const refreshHeld = new Promise<void>(resolve => (releaseRefresh = resolve));
      let refreshAnswered = () => {};
      const answered = new Promise<void>(resolve => (refreshAnswered = resolve));
      await page.route(
        url => url.pathname.endsWith(`/entities/${fixture.itemId}`),
        async route => {
          const response = await route.fetch();
          refreshAnswered();
          await refreshHeld;
          await route.fulfill({ response });
        }
      );
      await page.getByRole("link", { name: "Details", exact: true }).click();
      await answered;

      releaseUpload();
      await expect(page.getByRole("button", { name: "View video" })).toBeVisible();
      releaseRefresh();

      // The new quantity shows that the older answer has been applied.
      await expect(page.getByRole("definition").filter({ hasText: /^7/ })).toBeVisible();
      await expect(page.getByRole("button", { name: "View video" })).toBeVisible();
    });

    test("reports a delete cut off by the network", async ({ page, request }) => {
      const fixture = await seed(request);
      const response = await request.post(`/api/v1/entities/${fixture.itemId}/attachments`, {
        headers: { Authorization: fixture.token },
        multipart: { file: video(), name: "clip.webm" },
      });
      expect(response.ok()).toBe(true);
      await login(page, fixture);
      await page.goto(`/item/${fixture.itemId}`);
      await page.route(/\/attachments\//, route =>
        route.request().method() === "DELETE" ? route.abort() : route.fallback()
      );

      await page.getByRole("button", { name: "View video" }).click();
      const player = page.getByRole("dialog", { name: "clip.webm" });
      await player.getByRole("button", { name: "Delete" }).click();
      await page.getByRole("button", { name: "Confirm" }).click();

      await expect(page.getByText("Failed to delete attachment")).toBeVisible();
      await expect(player).toBeVisible();
    });
  });
});
