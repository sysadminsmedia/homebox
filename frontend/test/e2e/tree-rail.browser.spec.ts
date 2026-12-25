import { expect, test, type Page } from "@playwright/test";
import { setSessionCookies } from "./session";

test.use({ serviceWorkers: "block", viewport: { width: 390, height: 844 }, hasTouch: true });

async function registerAndLogin(page: Page) {
  const email = `tree-rail-${Date.now()}-${Math.random().toString(36).slice(2)}@example.com`;
  const password = "correct horse battery staple";

  await expect(async () => {
    const registered = await page.request.post("/api/v1/users/register", {
      data: { name: "Tree Rail Test", email, password, token: "" },
    });
    expect(registered.status()).toBe(204);
  }).toPass({ intervals: [5_000], timeout: 60_000 });

  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBe(true);
  await setSessionCookies(page, await login.json());
}

async function create(page: Page, url: string, data: object): Promise<string> {
  const response = await page.request.post(url, { data });
  expect(response.ok()).toBe(true);
  return (await response.json()).id;
}

// Every name the rail is asked for sits under one root, out of sight until opened.
const children = ["a", "m", "z"].flatMap(letter => Array.from({ length: 10 }, (_, i) => `${letter}-nested ${i + 10}`));

async function expectJumps(page: Page) {
  const rail = page.getByRole("navigation", { name: "Jump by letter" });
  const link = (name: string) => page.getByRole("link", { name, exact: true });
  await expect(rail).toBeVisible();
  await expect(link("m-nested 10")).toBeHidden();

  await rail.getByRole("button", { name: "Jump to M", exact: true }).tap();
  await expect(link("m-nested 10")).toBeInViewport();
  // Just under the header, not merely somewhere on screen.
  await expect.poll(async () => (await link("m-nested 10").boundingBox())!.y).toBeLessThan(200);

  await page.getByRole("button", { name: "Collapse Tree" }).tap();
  await expect(link("z-nested 10")).toBeHidden();
  await rail.getByRole("button", { name: "Jump to Z", exact: true }).tap();
  await expect(link("z-nested 10")).toBeInViewport();
}

test.describe("jump rail on trees", () => {
  test.describe.configure({ timeout: 90_000 });

  test.beforeEach(async ({ page }) => {
    await registerAndLogin(page);
  });

  test("reaches tags nested under a collapsed parent", async ({ page }) => {
    const tag = { description: "", color: "" };
    const parentId = await create(page, "/api/v1/tags", { ...tag, name: "Root tag" });
    for (const name of children) await create(page, "/api/v1/tags", { ...tag, name, parentId });

    await page.goto("/tags");
    await expectJumps(page);
  });

  test("reaches locations nested under a collapsed parent", async ({ page }) => {
    const types = await (await page.request.get("/api/v1/entity-types")).json();
    const entityTypeId = types.find((type: { isLocation: boolean }) => type.isLocation).id;
    const location = { description: "", quantity: 1, entityTypeId };
    const parentId = await create(page, "/api/v1/entities", { ...location, name: "Root location" });
    for (const name of children) await create(page, "/api/v1/entities", { ...location, name, parentId });

    await page.goto("/locations");
    await expectJumps(page);
  });
});
