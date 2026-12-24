import type { APIRequestContext, Page } from "@playwright/test";
import { expect, test } from "@playwright/test";

/** A minimal but well-formed PDF with one line of text on each page. */
function makePdf(pageCount: number, { locked = false } = {}): Buffer {
  const pageIds = Array.from({ length: pageCount }, (_, i) => 4 + i * 2);
  const objects = [
    "<< /Type /Catalog /Pages 2 0 R >>",
    `<< /Type /Pages /Kids [${pageIds.map(id => `${id} 0 R`).join(" ")}] /Count ${pageCount} >>`,
    "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
  ];
  for (const [i, id] of pageIds.entries()) {
    const content = `BT /F1 48 Tf 40 300 Td (Page ${i + 1}) Tj ET`;
    objects.push(
      `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Resources << /Font << /F1 3 0 R >> >> /Contents ${id + 1} 0 R >>`,
      `<< /Length ${content.length} >>\nstream\n${content}\nendstream`
    );
  }

  // An encryption dictionary whose keys match no password, so readers have to ask.
  let trailer = "";
  if (locked) {
    const key = `<${"ab".repeat(32)}>`;
    objects.push(`<< /Filter /Standard /V 1 /R 2 /O ${key} /U ${key} /P -4 >>`);
    trailer = ` /Encrypt ${objects.length} 0 R /ID [<${"00".repeat(16)}> <${"00".repeat(16)}>]`;
  }

  let body = "%PDF-1.4\n";
  const offsets = objects.map((object, i) => {
    const offset = body.length;
    body += `${i + 1} 0 obj\n${object}\nendobj\n`;
    return offset;
  });
  const xref = body.length;
  body += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n`;
  body += offsets.map(offset => `${String(offset).padStart(10, "0")} 00000 n \n`).join("");
  body += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R${trailer} >>\nstartxref\n${xref}\n%%EOF\n`;

  return Buffer.from(body, "latin1");
}

type Fixture = { token: string; attachmentToken: string; locationId: string; itemId: string };

async function api(request: APIRequestContext, token: string, method: "get" | "post", path: string, body?: unknown) {
  const response = await request[method](`/api/v1${path}`, {
    headers: token ? { Authorization: token } : {},
    ...(body === undefined ? {} : { data: body }),
  });

  expect(response.ok(), `${method.toUpperCase()} ${path} -> ${response.status()} ${await response.text()}`).toBe(true);

  return response.status() === 204 ? null : response.json();
}

async function upload(
  request: APIRequestContext,
  token: string,
  entityId: string,
  name: string,
  file: Buffer,
  { mimeType = "application/pdf", type = "manual" } = {}
) {
  const response = await request.post(`/api/v1/entities/${entityId}/attachments`, {
    headers: { Authorization: token },
    multipart: {
      file: { name, mimeType, buffer: file },
      type,
      name,
    },
  });
  expect(response.ok(), `upload ${name} -> ${response.status()} ${await response.text()}`).toBe(true);
}

const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhWpEfQAAAABJRU5ErkJggg==",
  "base64"
);

// The demo account the e2e server seeds (HBOX_DEMO). Registering throwaway users instead
// would push the suite over the registration rate limit.
const EMAIL = "demo@example.com";
const PASSWORD = "demodemo";

let workerUser: Pick<Fixture, "token" | "attachmentToken"> | undefined;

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

  const location = await entity("PDF Test Location", true);
  const item = await entity("PDF Test Item", false, location.id);

  return { ...workerUser, locationId: location.id, itemId: item.id };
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

/** True once something other than the blank page has been painted on the canvas. */
function hasInk(canvas: HTMLCanvasElement): boolean {
  if (!canvas.width || !canvas.height) return false;
  const { data } = canvas.getContext("2d")!.getImageData(0, 0, canvas.width, canvas.height);
  for (let i = 0; i < data.length; i += 4) {
    if (data[i + 3]! > 0 && data[i]! < 128) return true;
  }
  return false;
}

// Concurrent attachment writes hit SQLITE_BUSY against a sqlite backend.
test.describe.configure({ mode: "serial" });

test.describe("PDF attachment viewer", () => {
  for (const view of ["item", "item edit", "location", "location edit"] as const) {
    test(`renders a PDF from the ${view} page`, async ({ page, request }) => {
      const fixture = await seed(request);
      const id = view.startsWith("item") ? fixture.itemId : fixture.locationId;
      await upload(request, fixture.token, id, "manual.pdf", makePdf(3));

      await login(page, fixture);
      await page.goto(`/${view.split(" ")[0]}/${id}${view.endsWith("edit") ? "/edit" : ""}`);
      await page.getByRole("button", { name: "View PDF" }).click();

      const dialog = page.getByRole("dialog", { name: "manual.pdf" });
      await expect(dialog.getByTestId("pdf-page")).toHaveCount(3);
      const canvas = dialog.locator("canvas").first();
      await expect(canvas).toBeVisible();
      await expect.poll(() => canvas.evaluate(hasInk)).toBe(true);

      await expect(dialog.getByText("3 pages", { exact: true })).toBeVisible();

      // Zooming re-renders the page at the larger size. The canvas is replaced when that
      // happens, so measure the page holding it.
      const holder = dialog.getByTestId("pdf-page").first();
      const before = (await holder.boundingBox())!.width;
      await dialog.getByRole("button", { name: "Zoom in" }).click();
      await expect.poll(async () => (await holder.boundingBox())!.width).toBeGreaterThan(before);
      await expect.poll(() => canvas.evaluate(hasInk)).toBe(true);

      await dialog.getByRole("button", { name: "Close" }).click();
      await expect(dialog).toBeHidden();
    });
  }

  // A page is redrawn whenever its width changes, so it must not change while opening.
  // Browsers without `scrollbar-gutter` used to shrink it once the scrollbar appeared.
  test("lays pages out at their final width straight away", async ({ page, request }) => {
    const fixture = await seed(request);
    await upload(request, fixture.token, fixture.itemId, "manual.pdf", makePdf(3));

    await login(page, fixture);
    await page.goto(`/item/${fixture.itemId}`);
    await page.evaluate(() => {
      const widths = new Set<string>();
      Object.assign(window, { widths });
      new MutationObserver(() => {
        const first = document.querySelector<HTMLElement>("[data-testid=pdf-page]");
        if (first) widths.add(first.style.width);
      }).observe(document.body, { attributes: true, childList: true, subtree: true });
    });
    await page.getByRole("button", { name: "View PDF" }).click();

    const dialog = page.getByRole("dialog", { name: "manual.pdf" });
    await expect.poll(() => dialog.locator("canvas").first().evaluate(hasInk)).toBe(true);
    const widths = await page.evaluate(() => [...(window as unknown as { widths: Set<string> }).widths]);
    expect(widths).toHaveLength(1);
  });

  test("draws the next page before it is scrolled to", async ({ page, request }) => {
    const fixture = await seed(request);
    await upload(request, fixture.token, fixture.itemId, "manual.pdf", makePdf(3));

    await login(page, fixture);
    await page.goto(`/item/${fixture.itemId}`);
    await page.getByRole("button", { name: "View PDF" }).click();

    // At half size the second page starts just below the fold.
    const dialog = page.getByRole("dialog", { name: "manual.pdf" });
    await dialog.getByRole("button", { name: "Zoom out" }).click();
    await dialog.getByRole("button", { name: "Zoom out" }).click();
    await expect(dialog.getByTestId("pdf-page").nth(1).locator("canvas")).toBeAttached();
  });

  test("deletes the attachment from the viewer", async ({ page, request }) => {
    const fixture = await seed(request);
    await upload(request, fixture.token, fixture.itemId, "old-receipt.pdf", makePdf(1));

    await login(page, fixture);
    await page.goto(`/item/${fixture.itemId}`);
    await page.getByRole("button", { name: "View PDF" }).click();
    const dialog = page.getByRole("dialog", { name: "old-receipt.pdf" });
    await dialog.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("button", { name: "Confirm" }).click();

    await expect(dialog).toBeHidden();
    await expect(page.getByRole("button", { name: "View PDF" })).toHaveCount(0);
  });

  test("offers the download when a PDF cannot be read", async ({ page, request }) => {
    const fixture = await seed(request);
    await upload(request, fixture.token, fixture.itemId, "broken.pdf", Buffer.from("%PDF-1.4\nnot really"));

    await login(page, fixture);
    await page.goto(`/item/${fixture.itemId}`);
    await page.getByRole("button", { name: "View PDF" }).click();

    const dialog = page.getByRole("dialog", { name: "broken.pdf" });
    await expect(dialog.getByRole("alert")).toBeVisible();
    await expect(dialog.getByRole("link", { name: "Download" })).toBeVisible();
  });

  test("says why a password protected PDF cannot be shown", async ({ page, request }) => {
    const fixture = await seed(request);
    await upload(request, fixture.token, fixture.itemId, "locked.pdf", makePdf(1, { locked: true }));

    await login(page, fixture);
    await page.goto(`/item/${fixture.itemId}`);
    await page.getByRole("button", { name: "View PDF" }).click();

    const dialog = page.getByRole("dialog", { name: "locked.pdf" });
    await expect(dialog.getByRole("alert")).toContainText("password protected");
    await expect(dialog.getByRole("link", { name: "Download" })).toBeVisible();
  });
});

// The image viewer has to be mounted by each page that opens it, like the PDF viewer.
test("views a photo from the location edit page", async ({ page, request }) => {
  const fixture = await seed(request);
  await upload(request, fixture.token, fixture.locationId, "shelf.png", PNG, { mimeType: "image/png", type: "photo" });

  await login(page, fixture);
  await page.goto(`/location/${fixture.locationId}/edit`);
  await page.locator("li", { hasText: "shelf.png" }).locator("button:not([aria-label])").click();

  await expect(page.getByRole("dialog").locator("img")).toBeVisible();
});
