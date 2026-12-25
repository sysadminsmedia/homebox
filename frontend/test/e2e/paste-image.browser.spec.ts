import type { APIRequestContext, Locator, Page } from "@playwright/test";
import { expect, test } from "@playwright/test";
import { setSessionCookies } from "./session";

// 1x1 transparent PNG.
const PNG_BASE64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==";

const PASSWORD = "ThisIsAStrongDemoPass";

type Fixture = {
  token: string;
  attachmentToken: string;
  locationId: string;
  itemId: string;
};

async function api(request: APIRequestContext, token: string, method: "get" | "post", path: string, body?: unknown) {
  const response = await request[method](`/api/v1${path}`, {
    headers: token ? { Authorization: token } : {},
    ...(body === undefined ? {} : { data: body }),
  });

  expect(response.ok(), `${method.toUpperCase()} ${path} -> ${response.status()} ${await response.text()}`).toBe(true);

  return response.status() === 204 ? null : response.json();
}

type User = Pick<Fixture, "token" | "attachmentToken">;

// One throwaway user per worker: registration is rate limited (5/min per IP), so
// registering for every test trips it once a few browsers run in parallel. Each test
// still gets its own location and item below, so the tests stay independent.
let workerUser: User | undefined;

async function user(request: APIRequestContext): Promise<User> {
  if (workerUser) {
    return workerUser;
  }

  const email = `paste-${Date.now()}-${Math.floor(Math.random() * 1e6)}@example.com`;

  await api(request, "", "post", "/users/register", { email, name: "Paste Test", password: PASSWORD });

  const { token, attachmentToken } = await api(request, "", "post", "/users/login", {
    username: email,
    password: PASSWORD,
    stayLoggedIn: false,
  });

  workerUser = { token, attachmentToken };
  return workerUser;
}

/**
 * Seeds this worker's throwaway user with a fresh location and item. The user lives in
 * its own group, so nothing already in the database is touched.
 */
async function seed(request: APIRequestContext): Promise<Fixture> {
  const { token, attachmentToken } = await user(request);

  const entityTypes = await api(request, token, "get", "/entity-types");
  const typeId = (isLocation: boolean) =>
    (entityTypes.items ?? entityTypes).find((type: { isLocation: boolean }) => type.isLocation === isLocation).id;

  const location = await api(request, token, "post", "/entities", {
    name: "Paste Test Location",
    description: "",
    quantity: 1,
    tagIds: [],
    entityTypeId: typeId(true),
  });

  const item = await api(request, token, "post", "/entities", {
    name: "Paste Test Item",
    description: "",
    quantity: 1,
    tagIds: [],
    parentId: location.id,
    entityTypeId: typeId(false),
  });

  return { token, attachmentToken, locationId: location.id, itemId: item.id };
}

async function login(page: Page, fixture: Fixture) {
  await setSessionCookies(page, fixture);
  await page.goto("/home");
  await expect(page).toHaveURL("/home");
  // Let the home page finish loading: navigating away mid-load makes WebKit abort the
  // next page.goto with "Frame load interrupted".
  await page.waitForLoadState("networkidle");
}

/**
 * Firefox builds a constructed ClipboardEvent with an *empty* copy of the DataTransfer it
 * is handed, so a synthetic paste cannot carry a file there. Real pastes are unaffected -
 * this is purely a limit on what the test harness can fake.
 */
async function supportsSyntheticPaste(page: Page): Promise<boolean> {
  return page.evaluate(() => {
    const transfer = new DataTransfer();
    transfer.items.add(new File(["x"], "probe.png", { type: "image/png" }));
    return new ClipboardEvent("paste", { clipboardData: transfer }).clipboardData?.files.length === 1;
  });
}

/** Dispatches the paste event a browser fires when the clipboard holds an image. */
async function pasteImage(page: Page) {
  await page.evaluate(async base64 => {
    const blob = await (await fetch(`data:image/png;base64,${base64}`)).blob();
    const transfer = new DataTransfer();
    transfer.items.add(new File([blob], "image.png", { type: "image/png" }));

    document.dispatchEvent(new ClipboardEvent("paste", { clipboardData: transfer, bubbles: true, cancelable: true }));
  }, PNG_BASE64);
}

async function attachmentCount(request: APIRequestContext, fixture: Fixture, id: string): Promise<number> {
  const entity = await api(request, fixture.token, "get", `/entities/${id}`);
  return entity.attachments.length;
}

// Every test here registers a user and writes an attachment. Run them in order: against
// a sqlite backend, concurrent attachment writes hit SQLITE_BUSY, the same reason
// `pnpm test:ci` runs vitest with --no-file-parallelism.
test.describe.configure({ mode: "serial" });

test.describe("paste image from clipboard", () => {
  test("pastes into the entity create modal", async ({ page, request }) => {
    test.skip(!(await supportsSyntheticPaste(page)), "browser cannot carry a file in a synthetic paste");

    const fixture = await seed(request);
    await login(page, fixture);

    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Item / Asset" }).click();
    // The upload button is aria-hidden - the file input stacked on top of it is the
    // real control - so anchor on the input itself.
    await expect(page.locator("input#photo-uploader")).toBeAttached();

    await pasteImage(page);

    // The pasted image shows up as a preview thumbnail before the item is created.
    await expect(page.locator("img[src^='data:image/png']").first()).toBeVisible();

    const itemName = `Pasted Photo Item ${Date.now()}`;
    await page.getByLabel(/^Item Name/).fill(itemName);
    await page.getByRole("combobox", { name: /Parent Location/ }).click();
    await page.getByPlaceholder("Search Locations").fill("Paste Test Location");
    await expect(page.getByRole("option", { name: "Paste Test Location" })).toBeVisible();
    // The option list re-renders as results settle, so drive it from the keyboard
    // rather than racing a click against a moving target.
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("Enter");
    await expect(page.getByRole("combobox", { name: /Parent Location/ })).toContainText("Paste Test Location");

    const upload = page.waitForResponse(r => /\/attachments$/.test(r.url()) && r.request().method() === "POST");
    await page.getByRole("button", { name: "Create", exact: true }).last().click();
    await upload;

    // ...and is attached to the item that gets created.
    const created = await api(request, fixture.token, "get", `/entities?q=${encodeURIComponent(itemName)}`);
    const detail = await api(request, fixture.token, "get", `/entities/${created.items[0].id}`);
    expect(detail.attachments).toHaveLength(1);
    expect(detail.attachments[0].title).toMatch(/^pasted-image-\d{8}-\d{6}\.png$/);
    expect(detail.attachments[0].mimeType).toBe("image/png");
  });

  test("pastes an attachment onto the item edit page", async ({ page, request }) => {
    test.skip(!(await supportsSyntheticPaste(page)), "browser cannot carry a file in a synthetic paste");

    const fixture = await seed(request);
    await login(page, fixture);

    expect(await attachmentCount(request, fixture, fixture.itemId)).toBe(0);

    await page.goto(`/item/${fixture.itemId}/edit`);
    await expect(page.getByText("Attachments").first()).toBeVisible();

    await pasteImage(page);

    await expect(page.getByText("Attachment uploaded")).toBeVisible();
    await expect.poll(() => attachmentCount(request, fixture, fixture.itemId)).toBe(1);
  });

  test("pastes an attachment onto the location edit page", async ({ page, request }) => {
    test.skip(!(await supportsSyntheticPaste(page)), "browser cannot carry a file in a synthetic paste");

    const fixture = await seed(request);
    await login(page, fixture);

    expect(await attachmentCount(request, fixture, fixture.locationId)).toBe(0);

    await page.goto(`/location/${fixture.locationId}/edit`);
    await expect(page.getByText("Attachments").first()).toBeVisible();

    await pasteImage(page);

    await expect(page.getByText("Attachment uploaded")).toBeVisible();
    await expect.poll(() => attachmentCount(request, fixture, fixture.locationId)).toBe(1);
  });

  test("uploads via the Paste Image button", async ({ page, context, request, browserName }) => {
    // Only Chromium lets Playwright pre-grant the clipboard permissions this needs.
    test.skip(browserName !== "chromium", "clipboard permissions are chromium-only in playwright");

    await context.grantPermissions(["clipboard-read", "clipboard-write"]);

    const fixture = await seed(request);
    await login(page, fixture);

    await page.goto(`/item/${fixture.itemId}/edit`);
    await expect(page.getByTestId("paste-image-button")).toBeVisible();

    await page.evaluate(async base64 => {
      const blob = await (await fetch(`data:image/png;base64,${base64}`)).blob();
      await navigator.clipboard.write([new ClipboardItem({ "image/png": blob })]);
    }, PNG_BASE64);

    await page.getByTestId("paste-image-button").click();

    await expect(page.getByText("Attachment uploaded")).toBeVisible();
    await expect.poll(() => attachmentCount(request, fixture, fixture.itemId)).toBe(1);
  });

  test("leaves ordinary text pastes alone", async ({ page, context, request, browserName }) => {
    test.skip(browserName !== "chromium", "needs clipboard permissions to paste for real");

    await context.grantPermissions(["clipboard-read", "clipboard-write"]);

    const fixture = await seed(request);
    await login(page, fixture);

    await page.goto(`/item/${fixture.itemId}/edit`);

    // The label carries a trailing character counter, hence the prefix match.
    const name = page.getByLabel(/^Name/);
    await expect(name).toHaveValue("Paste Test Item");
    await name.fill("");

    await page.evaluate(() => navigator.clipboard.writeText("Pasted Name"));
    await name.focus();
    await page.keyboard.press("ControlOrMeta+v");

    // The paste listener must not swallow text pastes into form fields.
    await expect(name).toHaveValue("Pasted Name");
  });
});

test.describe("barcode product images", () => {
  // The lookup fixture must reach Playwright rather than the app service worker.
  test.use({ serviceWorkers: "block" });

  const barcode = "602508888076";
  const recordName = "Imported Discogs record";
  const releaseID = "28577464";

  function product(name: string) {
    return {
      barcode,
      imageBase64: "",
      imageURL: "",
      item: { name, description: "Imported from Discogs" },
      manufacturer: "Example Label",
      modelNumber: "EX-123",
      fields: [{ type: "text", name: "Discogs Release ID", textValue: releaseID }],
      search_engine_name: "discogs.com",
    };
  }

  const card = (dialog: Locator, name: string) => dialog.getByRole("listitem").filter({ hasText: name });
  const select = (dialog: Locator, name: string) => card(dialog, name).getByRole("button");

  async function searchBarcode(page: Page, value = barcode) {
    const dialog = page.getByRole("dialog", { name: "Import product" });
    const enable = dialog.getByRole("button", { name: "Enable product lookups" });
    await expect(dialog.getByLabel("Product's barcode")).toBeVisible();
    // External lookups are opt-in per device, and every test starts on a fresh one.
    if (await enable.isVisible()) await enable.click();
    await dialog.getByLabel("Product's barcode").fill(value);
    await dialog.getByRole("button", { name: "Search product" }).click();
    return dialog;
  }

  test("nothing is looked up before the user opts in", async ({ page, request }) => {
    const fixture = await seed(request);
    const lookups: URL[] = [];
    await page.route("**/api/v1/products/search-from-barcode?*", route => {
      lookups.push(new URL(route.request().url()));
      return route.fulfill({ json: [product(recordName)] });
    });
    await login(page, fixture);
    await page.goto(`/location/${fixture.locationId}`);
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Item / Asset" }).click();
    await page.getByRole("dialog").locator('button[data-pos="end"]').click();

    const dialog = page.getByRole("dialog", { name: "Import product" });
    await dialog.getByLabel("Product's barcode").fill(barcode);
    await dialog.getByRole("button", { name: "Search product" }).click();
    await expect(dialog.getByRole("button", { name: "Enable product lookups" })).toBeVisible();
    await page.waitForLoadState("networkidle");
    expect(lookups).toHaveLength(0);

    await dialog.getByRole("button", { name: "Enable product lookups" }).click();
    await expect(card(dialog, recordName)).toBeVisible();
    expect(lookups).toHaveLength(1);
    // Images stay off until they are turned on in the profile.
    expect(lookups[0]!.searchParams.get("includeImages")).toBe("false");
  });

  test("a barcode can be kept without any lookup", async ({ page, request }) => {
    const fixture = await seed(request);
    await login(page, fixture);
    await page.goto(`/location/${fixture.locationId}`);
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Item / Asset" }).click();
    const createDialog = page.getByRole("dialog");
    await createDialog.getByLabel(/ Name/).fill("Kept draft name");
    await createDialog.locator('button[data-pos="end"]').click();

    const dialog = page.getByRole("dialog", { name: "Import product" });
    await dialog.getByLabel("Product's barcode").fill(barcode);
    await dialog.getByRole("button", { name: "Use barcode only" }).click();

    await expect(createDialog.getByLabel("Product barcode (optional)")).toHaveValue(barcode);
    await expect(createDialog.getByLabel(/ Name/)).toHaveValue("Kept draft name");
  });

  test("a second import replaces the first one's barcode, and edits drop stale results", async ({ page, request }) => {
    const fixture = await seed(request);
    const secondBarcode = "036000291452";
    await page.route("**/api/v1/products/search-from-barcode?*", route => {
      const code = new URL(route.request().url()).searchParams.get("productEAN");
      return route.fulfill({ json: [product(code === barcode ? "First record" : "Second record")] });
    });
    await login(page, fixture);
    await page.goto(`/location/${fixture.locationId}`);
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Item / Asset" }).click();
    const createDialog = page.getByRole("dialog");
    const openLookup = createDialog.locator('button[data-pos="end"]');

    await openLookup.click();
    let lookup = await searchBarcode(page);
    await select(lookup, "First record").click();
    await lookup.getByRole("button", { name: "Import selected" }).click();
    await expect(createDialog.getByLabel("Product barcode (optional)")).toHaveValue(barcode);

    await openLookup.click();
    lookup = await searchBarcode(page);
    await select(lookup, "First record").click();
    await lookup.getByLabel("Product's barcode").fill(secondBarcode);
    await expect(card(lookup, "First record")).toHaveCount(0);
    await expect(lookup.getByRole("button", { name: "Import selected" })).toBeDisabled();

    await lookup.getByRole("button", { name: "Search product" }).click();
    await select(lookup, "Second record").click();
    await lookup.getByRole("button", { name: "Import selected" }).click();
    await expect(createDialog.getByLabel(/ Name/)).toHaveValue("Second record");
    await expect(createDialog.getByLabel("Product barcode (optional)")).toHaveValue(secondBarcode);

    // The next item starts clean: a barcode typed for it is the user's own.
    await createDialog.getByRole("button", { name: "Create and Add Another" }).click();
    await expect(createDialog.getByLabel("Product barcode (optional)")).toHaveValue("");
    await createDialog.getByLabel("Product barcode (optional)").fill(secondBarcode);
    await openLookup.click();
    lookup = await searchBarcode(page, barcode);
    await select(lookup, "First record").click();
    await lookup.getByRole("button", { name: "Import selected" }).click();
    await expect(createDialog.getByLabel("Product barcode (optional)")).toHaveValue(secondBarcode);
  });

  test("keeping only another barcode drops the earlier import's details", async ({ page, request }) => {
    const fixture = await seed(request);
    await page.route("**/api/v1/products/search-from-barcode?*", route =>
      route.fulfill({ json: [product(recordName)] })
    );
    await login(page, fixture);
    await page.goto(`/location/${fixture.locationId}`);
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Item / Asset" }).click();
    const createDialog = page.getByRole("dialog");
    const openLookup = createDialog.locator('button[data-pos="end"]');

    await openLookup.click();
    let lookup = await searchBarcode(page);
    await select(lookup, recordName).click();
    await lookup.getByRole("button", { name: "Import selected" }).click();
    await expect(createDialog.getByLabel(/ Name/)).toHaveValue(recordName);

    await openLookup.click();
    lookup = page.getByRole("dialog", { name: "Import product" });
    await lookup.getByLabel("Product's barcode").fill("036000291452");
    await lookup.getByRole("button", { name: "Use barcode only" }).click();
    await expect(createDialog.getByLabel("Product barcode (optional)")).toHaveValue("036000291452");
    await expect(createDialog.getByLabel(/ Name/)).toHaveValue("");
    await expect(createDialog.getByLabel(/ Description/)).toHaveValue("");
  });

  test("a template's barcode is shown and can be cleared", async ({ page, request }) => {
    const fixture = await seed(request);
    const template = await api(request, fixture.token, "post", "/templates", {
      name: "Barcoded template",
      fields: [{ type: "text", name: "Product Barcode", textValue: barcode }],
    });
    await login(page, fixture);
    await page.goto(`/location/${fixture.locationId}`);
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Item / Asset" }).click();
    const dialog = page.getByRole("dialog");
    // Let the form settle first: a re-render closes an early picker.
    await expect(dialog.getByRole("combobox").filter({ hasText: "Paste Test Location" })).toBeVisible();
    await page.waitForLoadState("networkidle");
    // The list re-renders as templates arrive, so retry until the pick lands.
    const option = page.getByRole("option", { name: template.name });
    await expect(async () => {
      if (!(await option.isVisible())) await dialog.getByRole("combobox", { name: "Apply a template" }).click();
      await option.click({ timeout: 2000 });
    }).toPass();
    const input = dialog.getByLabel("Product barcode (optional)");
    await expect(input).toHaveValue(barcode);

    await input.fill("");
    await dialog.getByLabel(/ Name/).fill("No barcode here");
    const created = page.waitForResponse(
      response => response.request().method() === "POST" && response.url().endsWith("/create-item")
    );
    await dialog.getByRole("button", { name: "Create", exact: true }).click();
    const item = await (await created).json();
    expect(item.fields.filter((f: { textValue: string }) => f.textValue === barcode)).toEqual([]);
  });

  test("an entity type's default template brings its barcode", async ({ page, request }) => {
    const fixture = await seed(request);
    const template = await api(request, fixture.token, "post", "/templates", {
      name: "Default barcoded template",
      fields: [{ type: "text", name: "Product Barcode", textValue: barcode }],
    });
    await api(request, fixture.token, "post", "/entity-types", {
      name: "Barcoded kind",
      icon: "",
      isLocation: false,
      defaultTemplateId: template.id,
    });
    await login(page, fixture);
    await page.goto(`/location/${fixture.locationId}`);
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Item / Asset" }).click();
    const dialog = page.getByRole("dialog");
    await expect(dialog.getByRole("combobox").filter({ hasText: "Paste Test Location" })).toBeVisible();
    await page.waitForLoadState("networkidle");
    await dialog.getByRole("combobox", { name: "Entity Type" }).click();
    await page.getByRole("option", { name: "Barcoded kind" }).click();
    await expect(dialog.getByLabel("Product barcode (optional)")).toHaveValue(barcode);
  });

  for (const importing of [false, true]) {
    const how = importing ? "importing a product" : "keeping only the barcode";
    test(`a subitem keeps its chosen parent after ${how}`, async ({ page, request }) => {
      const fixture = await seed(request);
      const original = await api(request, fixture.token, "get", `/entities/${fixture.itemId}`);
      const chosen = await api(request, fixture.token, "post", "/entities", {
        name: `Chosen parent ${how}`,
        entityTypeId: original.entityType.id,
        parentId: fixture.locationId,
        quantity: 1,
      });
      await page.route("**/api/v1/products/search-from-barcode?*", route =>
        route.fulfill({ json: [product(recordName)] })
      );
      await login(page, fixture);
      await page.goto(`/item/${fixture.itemId}`);
      await page.getByRole("button", { name: "Create Subitem" }).click();
      const dialog = page.getByRole("dialog");
      const parent = dialog.getByRole("combobox", { name: "Parent Item" });
      await expect(parent).toContainText("Paste Test Item");
      await parent.click();
      await page.getByPlaceholder("Type to search…").fill(chosen.name);
      await page.getByRole("option", { name: chosen.name, exact: true }).click();
      await expect(parent).toContainText(chosen.name);
      await dialog.getByLabel(/ Name/).fill("Draft subitem");

      await dialog.locator('button[data-pos="end"]').click();
      if (importing) {
        const lookup = await searchBarcode(page);
        await select(lookup, recordName).click();
        await lookup.getByRole("button", { name: "Import selected" }).click();
      } else {
        const lookup = page.getByRole("dialog", { name: "Import product" });
        await lookup.getByLabel("Product's barcode").fill(barcode);
        await lookup.getByRole("button", { name: "Use barcode only" }).click();
      }

      await expect(dialog.getByLabel("Product barcode (optional)")).toHaveValue(barcode);
      await expect(parent).toContainText(chosen.name);
      const created = page.waitForResponse(
        response => response.request().method() === "POST" && new URL(response.url()).pathname === "/api/v1/entities"
      );
      await dialog.getByRole("button", { name: "Create", exact: true }).click();
      const response = await created;
      expect(response.status()).toBe(201);
      expect(response.request().postDataJSON()).toMatchObject({ parentId: chosen.id });
    });
  }

  test("a location offers no product barcode", async ({ page, request }) => {
    const fixture = await seed(request);
    await login(page, fixture);
    await page.goto(`/location/${fixture.locationId}`);
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Location", exact: true }).click();

    const dialog = page.getByRole("dialog");
    await expect(dialog.getByRole("button", { name: "Create", exact: true })).toBeVisible();
    await expect(dialog.locator('button[data-pos="end"]')).toHaveCount(0);
    await expect(dialog.getByLabel("Product barcode (optional)")).toHaveCount(0);
  });

  test("an earlier subitem dialog cannot overwrite an imported record", async ({ page, request }) => {
    const fixture = await seed(request);
    const template = await api(request, fixture.token, "post", "/templates", {
      name: "Saved template",
      defaultName: "Wrong name from earlier dialog",
      description: "",
      fields: [],
    });

    await page.route("**/api/v1/products/search-from-barcode?*", route =>
      route.fulfill({ json: [product(recordName)] })
    );
    await login(page, fixture);
    await page.goto(`/item/${fixture.itemId}`);
    const openSubitem = page.getByRole("button", { name: "Create Subitem" });
    await expect(openSubitem).toBeVisible();

    const delayedPath = `/api/v1/entities/${fixture.itemId}`;
    const parentStarted = page.waitForRequest(req => new URL(req.url()).pathname === delayedPath);
    const releaseParent = Promise.withResolvers<void>();
    await page.route(
      `**${delayedPath}`,
      async route => {
        await releaseParent.promise;
        await route.continue();
      },
      { times: 1 }
    );

    await page.evaluate(id => localStorage.setItem("homebox:lastUsedTemplate", id), template.id);
    await openSubitem.click();
    await parentStarted;
    const subitemDialog = page.getByRole("dialog");
    await subitemDialog.locator('button[data-pos="end"]').click();

    try {
      const lookup = await searchBarcode(page);
      await select(lookup, recordName).click();
      await lookup.getByRole("button", { name: "Import selected" }).click();
      const createDialog = page.getByRole("dialog");
      const name = createDialog.getByLabel(/ Name/);
      await expect(name).toHaveValue(recordName);

      const parentResponse = page.waitForResponse(response => new URL(response.url()).pathname === delayedPath);
      releaseParent.resolve();
      await parentResponse;
      await page.waitForLoadState("networkidle");
      await expect(name).toHaveValue(recordName);

      // The stale parent response must not disturb the location picked here.
      const location = createDialog.getByRole("combobox", { name: /Parent Location/ });
      await location.click();
      await page.getByPlaceholder("Search Locations").fill("Paste Test Location");
      await expect(page.getByRole("option", { name: "Paste Test Location" }).first()).toBeVisible();
      await page.keyboard.press("ArrowDown");
      await page.keyboard.press("Enter");
      await expect(location).toContainText("Paste Test Location");

      const created = page.waitForResponse(
        response => response.request().method() === "POST" && new URL(response.url()).pathname === "/api/v1/entities"
      );
      await createDialog.getByRole("button", { name: "Create", exact: true }).click();
      const response = await created;
      expect(response.status()).toBe(201);
      // The lookup interrupted loading the parent; it is still a subitem of it.
      expect(response.request().postDataJSON()).toMatchObject({ parentId: fixture.itemId });
      const item = await response.json();
      expect(item.name).toBe(recordName);
      expect(item.manufacturer).toBe("Example Label");
      expect(item.modelNumber).toBe("EX-123");
      expect(item.fields).toEqual(
        expect.arrayContaining([expect.objectContaining({ name: "Discogs Release ID", textValue: releaseID })])
      );
    } finally {
      releaseParent.resolve();
    }
  });

  test("a cancelled barcode lookup cannot replace the next result", async ({ page, request }) => {
    const fixture = await seed(request);
    const secondBarcode = "036000291452";
    const oldLookupStarted = Promise.withResolvers<void>();
    const releaseOldLookup = Promise.withResolvers<void>();
    await page.route("**/api/v1/products/search-from-barcode?*", async route => {
      if (new URL(route.request().url()).searchParams.get("productEAN") === barcode) {
        oldLookupStarted.resolve();
        await releaseOldLookup.promise;
        // The browser may already have aborted the cancelled request.
        await route.fulfill({ json: [product("Outdated record")] }).catch(() => {});
        return;
      }
      await route.fulfill({ json: [product(recordName)] });
    });

    await login(page, fixture);
    await page.goto(`/item/${fixture.itemId}`);
    await page.getByRole("button", { name: "Create Subitem" }).click();
    await page.getByRole("dialog").locator('button[data-pos="end"]').click();

    try {
      const lookup = await searchBarcode(page);
      await oldLookupStarted.promise;
      await lookup.getByRole("button", { name: "Cancel", exact: true }).click();
      await expect(lookup.getByLabel("Product's barcode")).toBeEnabled({ timeout: 5000 });

      await searchBarcode(page, secondBarcode);
      await expect(card(lookup, recordName)).toBeVisible();
      releaseOldLookup.resolve();
      await page.waitForLoadState("networkidle");
      await expect(card(lookup, recordName)).toBeVisible();
    } finally {
      releaseOldLookup.resolve();
    }
  });

  test("a template chosen after import keeps the record's data and adds its own fields", async ({ page, request }) => {
    const fixture = await seed(request);
    const templateName = "Record shelf template";
    const template = await api(request, fixture.token, "post", "/templates", {
      name: templateName,
      defaultName: "This default must not replace the record",
      defaultDescription: "This default must not replace the attribution",
      defaultQuantity: 2,
      fields: [
        { type: "text", name: "Storage note", textValue: "Keep upright" },
        { type: "text", name: "Discogs Release ID", textValue: "Other release" },
      ],
    });
    await page.route("**/api/v1/products/search-from-barcode?*", route =>
      route.fulfill({ json: [product(recordName)] })
    );
    await login(page, fixture);
    await page.goto(`/location/${fixture.locationId}`);
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Item / Asset" }).click();
    await page.getByRole("dialog").locator('button[data-pos="end"]').click();

    const lookup = await searchBarcode(page);
    await expect(card(lookup, recordName).getByRole("link", { name: "Data provided by Discogs." })).toHaveAttribute(
      "href",
      `https://www.discogs.com/release/${releaseID}`
    );
    await select(lookup, recordName).click();
    await lookup.getByRole("button", { name: "Import selected" }).click();

    const createDialog = page.getByRole("dialog");
    await createDialog.getByRole("combobox", { name: "Apply a template" }).click();
    await page.getByRole("option", { name: templateName }).click();
    await expect(createDialog.getByText(`Using template: ${templateName}`)).toBeVisible();
    await expect(createDialog.getByLabel(/ Name/)).toHaveValue(recordName);

    const created = page.waitForResponse(response => {
      const url = new URL(response.url());
      return response.request().method() === "POST" && url.pathname === `/api/v1/templates/${template.id}/create-item`;
    });
    await createDialog.getByRole("button", { name: "Create", exact: true }).click();
    const response = await created;
    expect(response.status()).toBe(201);
    const item = await response.json();
    expect(item.name).toBe(recordName);
    expect(item.description).toBe("Imported from Discogs");
    expect(item.quantity).toBe(2);
    expect(item.manufacturer).toBe("Example Label");
    expect(item.modelNumber).toBe("EX-123");
    expect(item.fields).toEqual(
      expect.arrayContaining([
        expect.objectContaining({ name: "Storage note", textValue: "Keep upright" }),
        expect.objectContaining({ name: "Discogs Release ID", textValue: releaseID }),
      ])
    );
    expect(item.fields.filter((field: { name: string }) => field.name === "Discogs Release ID")).toHaveLength(1);
  });

  test("barcode import keeps the current location when the cover could not be downloaded", async ({
    page,
    request,
  }) => {
    await page.route("**/api/v1/products/search-from-barcode?*", route =>
      route.fulfill({
        json: [
          {
            barcode,
            imageURL: "https://example.com/cover.jpg",
            imageBase64: "",
            item: { name: "Record without a downloaded cover", description: "Imported from Discogs" },
            manufacturer: "Example Label",
            modelNumber: "EX-123",
            search_engine_name: "discogs.com",
          },
        ],
      })
    );

    const fixture = await seed(request);
    await login(page, fixture);
    await page.goto(`/location/${fixture.locationId}`);

    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await page.getByRole("menuitem", { name: "Item / Asset" }).click();
    const initialDialog = page.getByRole("dialog");
    await initialDialog.getByRole("button", { name: "Clear Location Selection" }).click();
    await initialDialog.locator('button[data-pos="end"]').click();

    const lookup = page.waitForResponse(response => response.url().includes("/api/v1/products/search-from-barcode?"));
    const barcodeDialog = await searchBarcode(page);
    expect((await lookup).status()).toBe(200);
    await select(barcodeDialog, "Record without a downloaded cover").click();
    await barcodeDialog.getByRole("button", { name: "Import selected" }).click();

    const createDialog = page.getByRole("dialog");
    await expect(createDialog.getByLabel(/ Name/)).toHaveValue("Record without a downloaded cover");
    await expect(createDialog.getByRole("combobox").filter({ hasText: "Paste Test Location" })).toBeVisible();
  });
});

test.describe("subitem locations", () => {
  // Playwright must see the selected parent's detail request to hold it open.
  test.use({ serviceWorkers: "block" });

  const cases = [
    { name: "without a template", withTemplate: false, lookupFails: false },
    { name: "with a template", withTemplate: true, lookupFails: false },
    { name: "when its lookup fails", withTemplate: true, lookupFails: true },
    { name: "when the parent has its own override", withTemplate: true, parentHasOverride: true },
  ];
  for (const { name, withTemplate, lookupFails, parentHasOverride } of cases) {
    test(`preserves the chosen location after switching parents ${name}`, async ({ page, request }) => {
      const fixture = await seed(request);
      const token = fixture.token;
      const originalParent = await api(request, token, "get", `/entities/${fixture.itemId}`);
      const originalLocation = await api(request, token, "get", `/entities/${fixture.locationId}`);
      const destination = await api(request, token, "post", "/entities", {
        name: "Other Parent Location",
        entityTypeId: originalLocation.entityType.id,
        quantity: 1,
      });
      // A separate physical location can only be set on an item whose
      // immediate parent is another item, not when it is itself a location.
      const container = parentHasOverride
        ? await api(request, token, "post", "/entities", {
            name: "Outer Container",
            entityTypeId: originalParent.entityType.id,
            parentId: destination.id,
            quantity: 1,
          })
        : destination;
      const newParent = await api(request, token, "post", "/entities", {
        name: `Other Container Item ${name}`,
        entityTypeId: originalParent.entityType.id,
        parentId: container.id,
        locationId: parentHasOverride ? fixture.locationId : null,
        quantity: 1,
      });
      const template = withTemplate
        ? await api(request, token, "post", "/templates", { name: `Location Regression Template ${name}`, fields: [] })
        : null;

      await login(page, fixture);
      await page.goto(`/item/${fixture.itemId}`);
      await page.getByRole("button", { name: "Create Subitem" }).click();
      const dialog = page.getByRole("dialog");
      const create = dialog.getByRole("button", { name: "Create", exact: true });
      const createAnother = dialog.getByRole("button", { name: "Create and Add Another" });
      const location = dialog.getByRole("combobox", { name: "Parent Location" });
      const parent = dialog.getByRole("combobox", { name: "Parent Item" });
      await expect(location).toContainText("Paste Test Location");
      await expect(parent).toContainText("Paste Test Item");
      if (template) {
        await dialog.getByRole("combobox", { name: "Apply a template" }).click();
        await page.getByRole("option", { name: template.name }).click();
        await expect(dialog.getByText(`Using template: ${template.name}`)).toBeVisible();
      }
      await dialog.getByLabel(/ Name/).fill("Subitem with its own location");
      await expect(create).toBeEnabled();

      const detailPath = `/api/v1/entities/${newParent.id}`;
      const started = page.waitForRequest(req => new URL(req.url()).pathname === detailPath);
      const release = Promise.withResolvers<void>();
      await page.route(
        `**${detailPath}`,
        async route => {
          await release.promise;
          if (lookupFails) {
            await route.abort("failed");
          } else {
            await route.continue();
          }
        },
        { times: 1 }
      );

      try {
        await parent.click();
        await page.getByPlaceholder("Type to search…").fill(newParent.name);
        await page.getByRole("option", { name: newParent.name, exact: true }).click();
        await started;
        await expect(parent).toContainText(newParent.name);
        await expect(location).toContainText("Paste Test Location");
        await expect(create).toBeDisabled({ timeout: 3000 });
        await expect(createAnother).toBeDisabled();
      } finally {
        release.resolve();
      }

      const createPath = template ? `/api/v1/templates/${template.id}/create-item` : "/api/v1/entities";
      const submitted = page.waitForResponse(
        response => response.request().method() === "POST" && new URL(response.url()).pathname === createPath
      );
      await expect(create).toBeEnabled();
      await create.click();
      const response = await submitted;
      expect(response.status()).toBe(201);
      expect(response.request().postDataJSON()).toMatchObject({
        parentId: newParent.id,
        locationId: fixture.locationId,
      });
      const item = await response.json();
      const saved = await api(request, token, "get", `/entities/${item.id}`);
      expect(saved.parent.id).toBe(newParent.id);
      expect(saved.location.id).toBe(fixture.locationId);
    });
  }
});
