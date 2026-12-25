import { expect, test, type Page } from "@playwright/test";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block", viewport: { width: 390, height: 844 }, hasTouch: true });

// A collection of its own, so other specs' items don't move the letters around.
async function registerAndLogin(page: Page) {
  const email = `search-${Date.now()}-${Math.random().toString(36).slice(2)}@example.com`;
  const password = "correct horse battery staple";

  await expect(async () => {
    const registered = await page.request.post("/api/v1/users/register", {
      data: { name: "Search Test", email, password, token: "" },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });

  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());
}

// Thirty names over three letters: enough for the jump rail and three pages.
async function createItems(page: Page) {
  for (const letter of ["a", "m", "z"]) {
    for (let i = 10; i < 20; i++) {
      const data = { name: `${letter}-thing ${i}`, description: "", quantity: 1 };
      const created = await page.request.post("/api/v1/entities", { data });
      expect(created.ok()).toBe(true);
      if (letter === "m" && i === 10) {
        const item = await created.json();
        const updated = await page.request.put(`/api/v1/entities/${item.id}`, {
          data: {
            ...data,
            id: item.id,
            entityTypeId: item.entityType.id,
            tagIds: [],
            fields: [{ type: "text", name: "Shelf", textValue: "top" }],
          },
        });
        expect(updated.ok()).toBe(true);
      }
    }
  }
}

const names = (page: Page) => page.locator("[data-list-row] h2");

test.describe("search filters and jump rail", () => {
  test.describe.configure({ timeout: 90_000 });

  test.beforeEach(async ({ page }) => {
    await registerAndLogin(page);
    await createItems(page);
  });

  test("a second letter wins over one still loading", async ({ page }) => {
    let release = () => {};
    const held = new Promise<void>(resolve => (release = resolve));
    await page.route(
      url => url.pathname.endsWith("/api/v1/entities") && url.searchParams.get("page") === "2",
      async route => {
        // Only the results of the page holding M are held back.
        if (route.request().url().includes("pageSize=12")) await held;
        await route.continue();
      }
    );

    await page.goto("/search?orderBy=name");
    const rail = page.getByRole("navigation", { name: "Jump by letter" });
    await expect(names(page).first()).toHaveText("a-thing 10");

    const pageTwo = page.waitForRequest(
      request => request.url().includes("page=2") && request.url().includes("pageSize=12")
    );
    await rail.getByRole("button", { name: "Jump to M", exact: true }).tap();
    await pageTwo;
    await rail.getByRole("button", { name: "Jump to A", exact: true }).tap();

    await expect(names(page).first()).toHaveText("a-thing 10");
    release();
    await expect(page).not.toHaveURL(/[?&]page=/);
    await expect(names(page).first()).toHaveText("a-thing 10");
  });

  test("a letter wins over a page just chosen", async ({ page }) => {
    await page.goto("/search?orderBy=name");
    await expect(names(page).first()).toHaveText("a-thing 10");

    // Both in one task: the page's own search is still waiting out its debounce.
    await page.evaluate(() => {
      const button = [...document.querySelectorAll("button")].find(b => b.textContent?.trim() === "2");
      button!.click();
      document.querySelector<HTMLButtonElement>('[aria-label="Jump to #"]')!.click();
    });

    // Past the debounce and the loading indicator.
    await page.waitForTimeout(1_500);
    await expect(page).not.toHaveURL(/[?&]page=/);
    await expect(names(page).first()).toHaveText("a-thing 10");
  });

  test("a jump goes by the current total, not the one on screen", async ({ page }) => {
    await page.goto("/search?orderBy=name");
    await expect(names(page).first()).toHaveText("a-thing 10");

    // Twenty more names ahead of Z than the results on screen know about.
    for (let i = 10; i < 30; i++) {
      const data = { name: `b-thing ${i}`, description: "", quantity: 1 };
      expect((await page.request.post("/api/v1/entities", { data })).ok()).toBe(true);
    }
    await page
      .getByRole("navigation", { name: "Jump by letter" })
      .getByRole("button", { name: "Jump to Z", exact: true })
      .tap();

    // The new account's locations are listed too, so 48 names now sort before Z:
    // the top of the fifth page. The 38 on screen only reach the fourth.
    await expect(page).toHaveURL(/[?&]page=5(&|$)/);
    await expect(names(page).first()).toHaveText("z-thing 10");
  });

  test("a jump within the page on screen reloads it", async ({ page }) => {
    await page.goto("/search?orderBy=name");
    await expect(names(page).first()).toHaveText("a-thing 10");

    const data = { name: "0-thing", description: "", quantity: 1 };
    expect((await page.request.post("/api/v1/entities", { data })).ok()).toBe(true);
    await page
      .getByRole("navigation", { name: "Jump by letter" })
      .getByRole("button", { name: "Jump to #", exact: true })
      .tap();

    await expect(names(page).first()).toHaveText("0-thing");
  });

  test("a dropped connection does not leave the results loading", async ({ page }) => {
    await page.goto("/search?orderBy=name");
    await expect(names(page).first()).toHaveText("a-thing 10");

    // Unrouting needs the same matcher, not one that looks alike.
    const results = (url: URL) => url.pathname.endsWith("/api/v1/entities");
    await page.route(results, route => route.abort());
    await page.getByRole("button", { name: "Search", exact: true }).last().tap();
    await expect(page.getByText("Failed to search items").first()).toBeVisible();
    await expect(page.locator("main [role=status] .animate-spin")).toHaveCount(0);

    await page.unroute(results);
    await page.getByRole("button", { name: "Search", exact: true }).last().tap();
    await expect(names(page).first()).toBeVisible();
  });

  test("a failed field lookup does not leave search locked", async ({ page }) => {
    await page.route(
      url => url.pathname.endsWith("/api/v1/entities/fields/values"),
      route => route.abort()
    );
    await page.goto("/search?orderBy=name&fieldSelector=true&fields=Shelf%3Dtop");
    await expect(names(page)).toHaveText(["m-thing 10"]);
  });

  test("clearing while the URL's filters are restored is not undone", async ({ page }) => {
    let release = () => {};
    const held = new Promise<void>(resolve => (release = resolve));
    await page.route(
      url => url.pathname.endsWith("/api/v1/tags"),
      async route => {
        await held;
        await route.continue();
      }
    );
    const created = await page.request.post("/api/v1/tags", { data: { name: "spare", description: "", color: "" } });
    expect(created.ok()).toBe(true);
    const { id } = await created.json();

    await page.goto(`/search?orderBy=name&q=thing&tag=${id}`);
    await page.getByRole("button", { name: "Clear all", exact: true }).tap();
    release();

    await expect(page).not.toHaveURL(/[?&](q|tag)=/);
    await expect(names(page).first()).toHaveText("a-thing 10");
    await page.waitForTimeout(1_000);
    await expect(page).not.toHaveURL(/[?&](q|tag)=/);
  });

  test("filters that could not be restored stay in the URL", async ({ page }) => {
    await page.route(
      url => url.pathname.endsWith("/api/v1/tags"),
      route => route.fulfill({ status: 500, json: { error: "unavailable" } })
    );
    await page.goto("/search?orderBy=name&archived=true&q=thing&tag=00000000-0000-0000-0000-000000000000");
    await expect(page.getByText("Failed to search items").first()).toBeVisible();

    // Removing another filter must not search without the one still missing.
    await page.getByRole("button", { name: /^Remove filter .*thing/ }).tap();
    await page.waitForTimeout(1_500);
    await expect(page).toHaveURL(/[?&]tag=/);

    await page.getByRole("button", { name: "Clear all", exact: true }).tap();
    await expect(page).not.toHaveURL(/[?&](q|tag)=/);
    await expect(names(page).first()).toHaveText("a-thing 10");
  });

  test("a failed store the URL does not filter by leaves search working", async ({ page }) => {
    await page.route(
      url => url.pathname.endsWith("/api/v1/tags"),
      route => route.fulfill({ status: 500, json: { error: "unavailable" } })
    );
    await page.goto("/search?orderBy=name&q=m-thing");
    await expect(names(page).first()).toHaveText("m-thing 10");
  });

  test("field filters and their chips stay in step", async ({ page }) => {
    await page.goto("/search?orderBy=name&fieldSelector=true&fields=Shelf%3Dtop");
    const chip = page.getByRole("button", { name: "Remove filter Shelf: top" });
    await expect(chip).toBeVisible();
    await expect(names(page)).toHaveText(["m-thing 10"]);

    // Deleting the row in the field editor, not the chip.
    await page.getByRole("button", { name: "Remove filter Shelf", exact: true }).tap();
    await expect(chip).toBeHidden();
    await expect(names(page)).toHaveCount(12);
    await expect(page).not.toHaveURL(/fields=/);

    // Choosing the criteria again applies them.
    await page.locator("#main-content").getByRole("button", { name: "Add", exact: true }).tap();
    await page.getByRole("combobox", { name: "Field", exact: true }).tap();
    await page.getByRole("option", { name: "Shelf" }).tap();
    await page.getByRole("combobox", { name: "Field Value" }).tap();
    await page.getByRole("option", { name: "top" }).tap();
    await expect(chip).toBeVisible();
    await expect(names(page)).toHaveText(["m-thing 10"]);
  });
});
