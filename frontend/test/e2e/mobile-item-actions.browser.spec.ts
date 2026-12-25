import type { Page } from "@playwright/test";
import { expect, test } from "@playwright/test";

// A phone: no hover, coarse pointer. Firefox has no mobile emulation.
test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, serviceWorkers: "block" });
test.skip(({ browserName }) => browserName === "firefox", "Firefox cannot emulate a mobile device");
test.use({ isMobile: async ({ browserName }, use) => use(browserName !== "firefox") });

// Signs in through the API: WebKit on Linux rejects the form's Domain=localhost cookies.
async function registerAndLogin(page: Page) {
  const email = `bulk-${Date.now()}-${Math.random().toString(36).slice(2)}@example.com`;
  const password = "correct horse battery staple";

  // Sign-up is rate limited per address.
  await expect(async () => {
    const registered = await page.request.post("/api/v1/users/register", {
      data: { name: "Bulk Test", email, password, token: "" },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });

  const response = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(response.ok()).toBeTruthy();
  const { token, attachmentToken } = await response.json();
  const origin = new URL(test.info().project.use.baseURL ?? "http://localhost:3000").origin;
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
      cookie("hb.auth.token", String(token).replace(/^Bearer /, ""), true),
      cookie("hb.auth.remember", "false", true),
      cookie("hb.auth.session", "true", false),
      cookie("hb.auth.attachment_token", attachmentToken, false),
    ]);
}

test("item actions and bulk operations on a phone", async ({ page }) => {
  test.slow();
  await registerAndLogin(page);

  // One more than a page of search results.
  const total = 13;
  let firstId = "";
  for (let i = 0; i < total; i++) {
    const created = await page.request.post("/api/v1/entities", {
      data: { name: `Widget ${i}`, description: "", quantity: 1 },
    });
    expect(created.ok()).toBeTruthy();
    firstId ||= (await created.json()).id;
  }

  // A query or trailing slash must not hide the details card.
  await page.goto(`/item/${firstId}/?from=test`);
  const increase = page.getByRole("button", { name: "Increase quantity" });
  await expect(increase.locator("..")).toHaveCSS("opacity", "1");
  expect((await increase.boundingBox())!.width).toBeGreaterThanOrEqual(44);

  const banner = page.getByRole("status").filter({ hasText: "This item is archived." });
  await page.getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Archive" }).click();
  await expect(banner).toBeVisible();
  await banner.getByRole("button", { name: "Restore from Archive" }).click();
  await expect(banner).toBeHidden();

  // The edit form loads only once pending changes are saved, so it is never stale.
  let release = () => {};
  let held = new Promise<void>(resolve => (release = resolve));
  const itemApi = (url: URL) => url.pathname === `/api/v1/entities/${firstId}`;
  await page.route(itemApi, async route => {
    if (route.request().method() === "PATCH") await held;
    await route.continue();
  });
  const archivedBox = page.getByRole("checkbox", { name: "Archived" });
  await page.getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Archive" }).click();
  await increase.click();
  await page.getByRole("link", { name: "Edit", exact: true }).click();
  await expect(page).toHaveURL(`/item/${firstId}/edit`);
  await expect(archivedBox).toBeHidden();
  release();
  await expect(archivedBox).toBeChecked();
  const saved = await (await page.request.get(`/api/v1/entities/${firstId}`)).json();
  expect(saved).toMatchObject({ archived: true, quantity: 2 });
  await page.unroute(itemApi);
  await page.getByRole("link", { name: "Details", exact: true }).click();

  // A change still waiting its turn must survive leaving the page. The one ahead of it fails, so nothing
  // refills the unmounted page before it runs, as when a bulk run on the sub-items is ahead.
  held = new Promise<void>(resolve => (release = resolve));
  let patches = 0;
  await page.route(itemApi, async route => {
    if (route.request().method() !== "PATCH") return route.continue();
    if (patches++ > 0) return route.continue();
    await held;
    await route.abort();
  });
  await banner.getByRole("button", { name: "Restore from Archive" }).click();
  await increase.click();
  await page.getByRole("link", { name: "Home" }).first().click();
  await expect(page).toHaveURL("/home");
  await expect(increase).toBeHidden();
  release();
  await expect
    .poll(async () => (await page.request.get(`/api/v1/entities/${firstId}`)).json())
    .toMatchObject({ archived: true, quantity: 3 });
  await page.unroute(itemApi);
  await page.goto(`/item/${firstId}`);
  await banner.getByRole("button", { name: "Restore from Archive" }).click();
  await expect(banner).toBeHidden();

  await page.route(itemApi, route => (route.request().method() === "PATCH" ? route.abort() : route.continue()));
  await increase.click();
  await expect(page.getByText("Failed to adjust quantity")).toBeVisible();
  await page.unroute(itemApi);

  // The edit form would save over an archive made behind its back, however its URL is spelled.
  await page.goto(`/item/${firstId}/edit/`);
  await page.getByRole("button", { name: "More actions" }).click();
  await expect(page.getByRole("menuitem", { name: "Duplicate" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Archive" })).toBeHidden();
  await page.keyboard.press("Escape");

  const bar = page.getByRole("region", { name: "Selected items" });
  const confirmDialog = page.getByRole("alertdialog");
  const selectAll = async () => {
    await page.getByRole("checkbox", { name: "Select Card" }).first().click();
    await expect(bar).toContainText("1 selected");
    await bar.getByRole("button", { name: `Select all ${total} matching` }).click();
    await expect(bar).toContainText(`${total} selected`);
  };
  const archivedCount = async () => {
    const response = await page.request.get("/api/v1/entities?q=Widget&includeArchived=true");
    const { items } = await response.json();
    return (items as { archived: boolean }[]).filter(i => i.archived).length;
  };

  await page.goto("/search?q=Widget");

  // Nothing can act on the partial selection while the rest is still loading.
  held = new Promise<void>(resolve => (release = resolve));
  const unpaged = (url: URL) => url.searchParams.get("q") === "Widget" && !url.searchParams.has("pageSize");
  await page.route(unpaged, async route => {
    await held;
    await route.continue();
  });
  await page.getByRole("checkbox", { name: "Select Card" }).first().click();
  await bar.getByRole("button", { name: `Select all ${total} matching` }).click();
  await expect(bar.getByRole("button", { name: "Archive" })).toBeDisabled();
  await expect(bar.getByRole("button", { name: "Delete" })).toBeDisabled();
  release();
  await expect(bar).toContainText(`${total} selected`);
  await expect(bar.getByRole("button", { name: "Archive" })).toBeEnabled();
  await page.unroute(unpaged);
  await bar.getByRole("button", { name: "Clear selection" }).click();

  await selectAll();

  // Cancelling leaves everything alone.
  await bar.getByRole("button", { name: "Delete" }).click();
  await expect(confirmDialog).toContainText(`Delete ${total} entries?`);
  await confirmDialog.getByRole("button", { name: "Cancel" }).click();
  await expect(bar).toContainText(`${total} selected`);

  await bar.getByRole("button", { name: "Move" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("combobox").click();
  await page.getByRole("option", { name: /Garage/ }).click();
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Location Changed")).toBeVisible();
  await expect(bar).toBeHidden();
  const moved = await (await page.request.get("/api/v1/entities?q=Widget")).json();
  expect(moved.items.map((i: { parent?: { name: string } }) => i.parent?.name)).toEqual(Array(total).fill("Garage"));

  await selectAll();
  // Leaving for an edit form while a bulk run is still writing.
  held = new Promise<void>(resolve => (release = resolve));
  const anyItem = (url: URL) => /^\/api\/v1\/entities\/[^/]+$/.test(url.pathname);
  await page.route(anyItem, async route => {
    if (route.request().method() === "PATCH") await held;
    await route.continue();
  });
  await bar.getByRole("button", { name: "Archive" }).click();
  await confirmDialog.getByRole("button", { name: "Confirm" }).click();
  await page.getByRole("link", { name: /Widget 12/ }).click();
  await page.getByRole("link", { name: "Edit", exact: true }).click();
  await expect(page).toHaveURL(/\/edit$/);
  await expect(archivedBox).toBeHidden();
  release();
  await expect(page.getByText(`Archived ${total} entries`)).toBeVisible();
  await expect(archivedBox).toBeChecked();
  await page.unroute(anyItem);
  expect(await archivedCount()).toBe(total);

  await page.goto("/search?q=Widget&archived=true");
  await selectAll();
  await bar.getByRole("button", { name: "Restore" }).click();
  await confirmDialog.getByRole("button", { name: "Confirm" }).click();
  await expect(page.getByText(`Restored ${total} entries`)).toBeVisible();
  expect(await archivedCount()).toBe(0);

  // Tags added after the results were listed, as an earlier bulk run does before the list reloads.
  const newTag = async (name: string) => {
    const response = await page.request.post("/api/v1/tags", {
      data: { name, description: "", color: "", icon: "" },
    });
    expect(response.ok()).toBeTruthy();
    return (await response.json()).id as string;
  };
  const tagNames = async () => {
    const response = await page.request.get("/api/v1/entities?q=Widget");
    const { items } = await response.json();
    return (items as { tags: { name: string }[] }[]).map(i => i.tags.map(t => t.name).sort());
  };
  const unlisted = await newTag("Added meanwhile");
  await newTag("Added now");

  await page.goto("/search?q=Widget");
  await selectAll();
  const listed = await (await page.request.get("/api/v1/entities?q=Widget")).json();
  for (const { id } of listed.items as { id: string }[]) {
    expect(
      (await page.request.patch(`/api/v1/entities/${id}`, { data: { id, tagIds: [unlisted] } })).ok()
    ).toBeTruthy();
  }

  await bar.getByRole("button", { name: "Tag" }).click();
  await dialog.getByRole("combobox", { name: "Add Tags" }).click();
  await page.getByRole("option", { name: "Added now" }).click();
  await page.keyboard.press("Escape");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Tags Changed")).toBeVisible();
  expect(await tagNames()).toEqual(Array(total).fill(["Added meanwhile", "Added now"]));
});
