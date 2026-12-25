import { expect, test, type Page } from "@playwright/test";
import { setSessionCookies } from "./session";

// A phone: no hover, coarse pointer. Firefox has no mobile emulation.
test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, serviceWorkers: "block" });
test.skip(({ browserName }) => browserName === "firefox", "Firefox cannot emulate a mobile device");
test.use({ isMobile: async ({ browserName }, use) => use(browserName !== "firefox") });

// One account for the file: sign-up is rate limited per address.
let session: { token: string; attachmentToken: string } | undefined;

async function signIn(page: Page) {
  if (!session) {
    const email = `shell-${Date.now()}-${Math.random().toString(36).slice(2)}@example.com`;
    const password = "correct horse battery staple";
    await expect(async () => {
      const registered = await page.request.post("/api/v1/users/register", {
        data: { name: "Shell Test", email, password, token: "" },
      });
      expect(registered.status()).toBe(204);
    }).toPass({ intervals: [5_000], timeout: 60_000 });
    const response = await page.request.post("/api/v1/users/login", {
      data: { username: email, password, stayLoggedIn: false },
    });
    expect(response.ok()).toBeTruthy();
    session = await response.json();
  }
  await setSessionCookies(page, session!);
}

// as when another device changes a setting
async function changeSettings(page: Page, changes: Record<string, string>) {
  const current = await (await page.request.get("/api/v1/users/self/settings")).json();
  const saved = await page.request.put("/api/v1/users/self/settings", { data: { ...current.item, ...changes } });
  expect(saved.ok()).toBeTruthy();
}

const tabBar = (page: Page) => page.getByRole("navigation", { name: "Quick navigation" });

test.describe.configure({ mode: "serial" });

test("the tab bar navigates, adds and opens the full menu, and is phone only", async ({ page }) => {
  test.slow();
  await signIn(page);
  await page.goto("/home");

  const bar = tabBar(page);
  await expect(bar).toBeVisible();
  await bar.getByRole("link", { name: "Locations" }).click();
  await expect(page).toHaveURL(/\/locations/);
  await expect(bar.getByRole("link", { name: "Locations" })).toHaveAttribute("aria-current", "page");

  await bar.getByRole("button", { name: "Add" }).click();
  await expect(page.getByRole("menuitem", { name: "Item / Asset" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Quick add" })).toBeVisible();
  await page.keyboard.press("Escape");

  await bar.getByRole("button", { name: "More" }).click();
  await expect(page.getByRole("dialog").getByRole("link", { name: "Warranties" })).toBeVisible();
  await page.keyboard.press("Escape");

  await page.setViewportSize({ width: 1024, height: 768 });
  await expect(bar).toBeHidden();
});

test("tab choices, the system theme and the date order apply without a reload", async ({ page }) => {
  await signIn(page);
  await page.emulateMedia({ colorScheme: "light" });
  await page.goto("/profile");

  await page.getByLabel("Center button").click();
  await page.getByRole("option", { name: "Scan" }).click();
  await page.getByLabel("Fourth tab").click();
  await page.getByRole("option", { name: "Tags" }).click();
  await expect(tabBar(page).getByRole("button", { name: "Scan" })).toBeVisible();
  await expect(tabBar(page).getByRole("link", { name: "Tags" })).toBeVisible();

  await page.getByLabel("Date Format").click();
  await page.getByRole("option", { name: "YYYY-MM-DD" }).click();
  await expect(page.getByText(/Example: Created .*\(\d{4}-\d{2}-\d{2}\)/)).toBeVisible();

  const html = page.locator("html");
  const themeColor = page.locator('meta[name="theme-color"]');
  await page.getByTestId("theme-system").click();
  await expect(html).toHaveAttribute("data-theme", "homebox");
  await expect(themeColor).toHaveAttribute("content", /^#[0-9a-f]{6}$/);
  const light = await themeColor.getAttribute("content");

  await page.emulateMedia({ colorScheme: "dark" });
  await expect(html).toHaveAttribute("data-theme", "night");
  await expect(themeColor).not.toHaveAttribute("content", light!);

  // applied again before the app starts
  await page.reload();
  await expect(html).toHaveClass(/theme-night/);
});

async function createWidget(page: Page, name: string) {
  const created = await page.request.post("/api/v1/entities", {
    data: { name, description: "", quantity: 1 },
  });
  expect(created.ok()).toBeTruthy();
}

test("the bulk action bar sits above the tab bar", async ({ page }) => {
  await signIn(page);
  await createWidget(page, "Shell widget");
  await page.goto("/search");

  await page.getByRole("checkbox", { name: "Select Card" }).first().click();
  const actions = page.getByRole("region", { name: "Selected items" });
  await expect(actions).toBeVisible();
  const actionsBox = (await actions.boundingBox())!;
  const barBox = (await tabBar(page).boundingBox())!;
  expect(actionsBox.y + actionsBox.height).toBeLessThanOrEqual(barBox.y + 0.5);

  await tabBar(page).getByRole("link", { name: "Home" }).click();
  await expect(page).toHaveURL("/home");
});

async function puller(page: Page) {
  const cdp = await page.context().newCDPSession(page);
  return async function pull() {
    const at = (y: number) => [{ x: 195, y }];
    await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: at(300) });
    for (let y = 320; y <= 600; y += 40) {
      await cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: at(y) });
    }
    await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
  };
}

test("pulling down at the top reloads, and a failed reload keeps the page", async ({ page, browserName }) => {
  test.skip(browserName !== "chromium", "Synthesizing a touch gesture needs the Chrome DevTools protocol");
  await signIn(page);
  await createWidget(page, "Pulled widget");
  await page.goto("/home");
  await expect(page.getByText("Pulled widget").first()).toBeVisible();

  const pull = await puller(page);

  const statistics = page.waitForRequest(request => request.url().includes("/api/v1/groups/statistics"));
  await pull();
  await statistics;

  await page.route("**/api/v1/**", route => route.abort());
  await expect(page.getByRole("status").filter({ hasText: "Refreshing" })).toHaveCount(0);
  await pull();
  await expect(page.getByText("Could not refresh.")).toBeVisible();
  await expect(page).toHaveURL("/home");
  await expect(page.getByText("Pulled widget").first()).toBeVisible();
});

test("offline, the banner clears the tab bar and nothing passes for new", async ({ page, context, browserName }) => {
  await signIn(page);
  await changeSettings(page, { mobileCenterAction: "add" });
  await page.goto("/home");
  const bar = tabBar(page);
  await expect(bar.getByRole("button", { name: "Add" })).toBeVisible();

  await context.setOffline(true);
  const banner = page.getByTestId("offline-banner");
  await expect(banner).toBeVisible();
  const bannerBox = (await banner.boundingBox())!;
  const barBox = (await bar.boundingBox())!;
  expect(bannerBox.y + bannerBox.height).toBeLessThanOrEqual(barBox.y + 0.5);

  await expect(bar.getByRole("button", { name: "Add" })).toHaveAttribute("aria-disabled", "true");
  await bar.getByRole("button", { name: "Add" }).click({ force: true });
  await expect(page.getByRole("menuitem", { name: "Item / Asset" })).toHaveCount(0);

  if (browserName === "chromium") {
    await (
      await puller(page)
    )();
    await expect(page.getByText("Could not refresh.")).toBeVisible();
  }
});

test("a query typed while a search is being pulled still reaches the address", async ({ page, browserName }) => {
  test.skip(browserName !== "chromium", "Synthesizing a touch gesture needs the Chrome DevTools protocol");
  await signIn(page);
  await page.goto("/search");
  const box = page.getByRole("textbox", { name: "Search", exact: true });
  await expect(box).toBeVisible();
  await page.waitForLoadState("networkidle");

  // the pull waits on the entity types; answer at once after typing, ahead of the typing delay
  let release = () => {};
  const held = new Promise<void>(resolve => (release = resolve));
  let asked = false;
  await page.route("**/api/v1/entity-types", async route => {
    const response = await route.fetch();
    asked = true;
    await held;
    await route.fulfill({ response });
  });

  await (
    await puller(page)
  )();
  await expect.poll(() => asked).toBe(true);
  await box.fill("typed during pull");
  release();

  await expect(page).toHaveURL(/q=typed/);
});

test("a pull still waiting when the search page is left leaves the address alone", async ({ page, browserName }) => {
  test.skip(browserName !== "chromium", "Synthesizing a touch gesture needs the Chrome DevTools protocol");
  await signIn(page);
  await page.goto("/home");

  // a failed search, so the pull has its query to write to the address again
  await tabBar(page).getByRole("link", { name: "Items" }).click();
  await page.waitForLoadState("networkidle");
  await page.route("**/api/v1/entities?*", route => route.abort());
  await page.getByRole("textbox", { name: "Search", exact: true }).fill("lantern");
  await expect(page.getByText("Failed to search items").first()).toBeVisible();
  await page.unroute("**/api/v1/entities?*");

  let release = () => {};
  const held = new Promise<void>(resolve => (release = resolve));
  let asked = false;
  await page.route("**/api/v1/entity-types", async route => {
    const response = await route.fetch();
    asked = true;
    await held;
    await route.fulfill({ response });
  });

  await (
    await puller(page)
  )();
  await expect.poll(() => asked).toBe(true);
  await tabBar(page).getByRole("link", { name: "Home" }).click();
  await expect(page).toHaveURL("/home");
  // and back again: the same path, but no longer the page that was pulled
  await page.unroute("**/api/v1/entities?*");
  await tabBar(page).getByRole("link", { name: "Items" }).click();
  await page.getByRole("textbox", { name: "Search", exact: true }).fill("chair");
  await expect(page).toHaveURL(/q=chair/);
  release();

  // nothing left to wait for once the indicator is gone
  await expect(page.getByTestId("pull-to-refresh")).toHaveCount(0);
  await expect(page).toHaveURL(/q=chair/);
});

test("an open date picker keeps its date when the date order changes", async ({ page }) => {
  await signIn(page);
  await changeSettings(page, { dateFormat: "DD.MM.YYYY" });
  await page.goto("/collection/invites");
  await page.getByRole("button", { name: "Create Invite" }).click();
  const input = page.getByRole("dialog").getByRole("textbox", { name: /date/i });
  await expect(input).toHaveValue(/^\d{2}\.\d{2}\.\d{4} /);
  const [, day, month, year] = (await input.inputValue()).match(/^(\d{2})\.(\d{2})\.(\d{4})/)!;

  await changeSettings(page, { dateFormat: "YYYY-MM-DD" });
  await expect(input).toHaveValue(new RegExp(`^${year}-${month}-${day} `));
});

test("the home-screen icons are served", async ({ page }) => {
  for (const [path, type] of [
    ["/apple-touch-icon.png", "image/png"],
    ["/mask-icon.svg", "image/svg+xml"],
  ] as const) {
    const response = await page.request.get(path);
    expect(response.ok()).toBeTruthy();
    expect(response.headers()["content-type"]).toContain(type);
  }
});
