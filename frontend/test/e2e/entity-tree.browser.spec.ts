import type { APIRequestContext, Page } from "@playwright/test";
import { expect, test } from "@playwright/test";

const PASSWORD = "ThisIsAStrongDemoPass";

async function api(request: APIRequestContext, token: string, method: "get" | "post", path: string, data?: unknown) {
  const response = await request[method](`/api/v1${path}`, {
    headers: token ? { Authorization: token } : {},
    data,
  });
  expect(response.ok(), `${path} -> ${response.status()}`).toBe(true);
  return response.status() === 204 ? null : response.json();
}

// Attic > Cabinet (item) > Drawer (location), and a Book type outside the menu
async function setup(page: Page, request: APIRequestContext) {
  const email = `tree-${Date.now()}-${Math.floor(Math.random() * 1e6)}@example.com`;
  await api(request, "", "post", "/users/register", {
    email,
    name: "Tree Test",
    password: PASSWORD,
  });
  const { token } = await api(request, "", "post", "/users/login", {
    username: email,
    password: PASSWORD,
  });

  const types: { id: string; name: string }[] = await api(request, token, "get", "/entity-types");
  const typeId = (name: string) => types.find(type => type.name === name)!.id;
  await api(request, token, "post", "/entity-types", { name: "Book" });
  const add = (name: string, type: string, parentId?: string) =>
    api(request, token, "post", "/entities", {
      name,
      entityTypeId: typeId(type),
      parentId,
      quantity: 1,
    });
  const attic = await add("Tree Attic", "Location");
  const cabinet = await add("Tree Cabinet", "Item", attic.id);
  await add("Tree Drawer", "Location", cabinet.id);

  await page.goto("/");
  await page.fill("input[type='text']", email);
  await page.fill("input[type='password']", PASSWORD);
  await page.click("button[type='submit']");
  await expect(page).toHaveURL("/home");
}

test.describe("entity types", () => {
  test.skip(({ browserName }) => browserName === "webkit", "needs the login workaround from the paste spec");

  test("the tree keeps shown entities reachable and remembers its filter", async ({ page, request }) => {
    await setup(page, request);
    await page.goto("/locations");
    await expect(page).toHaveURL("/tree");

    await page.getByRole("button", { name: "Expand Tree" }).click();
    const tree = page.getByRole("tree");
    await expect(tree.getByRole("link", { name: "Tree Drawer" })).toBeVisible();

    await page.getByRole("button", { name: "Types" }).click();
    const saved = page.waitForResponse(r => /"hiddenTreeTypes":\["/.test(r.request().postData() ?? ""));
    await page.getByRole("checkbox", { name: "Item" }).click();
    await saved;
    await page.keyboard.press("Escape");
    await expect(tree.getByRole("link", { name: "Tree Cabinet" })).toHaveClass(/italic/);
    await expect(tree.getByRole("link", { name: "Tree Drawer" })).toBeVisible();

    await page.reload();
    await expect(page.getByRole("button", { name: "Types (2/3)" })).toBeVisible();
  });

  test("the Create menu offers what the collection chose", async ({ page, request }) => {
    await setup(page, request);
    await page.goto("/collection/entity-types");
    await page.getByRole("checkbox", { name: "Book" }).click();
    await page.getByRole("button", { name: "Move Book up" }).click();
    await page.getByRole("button", { name: "Move Item up" }).waitFor();
    await page.getByRole("checkbox", { name: "Item" }).click();

    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await expect(page.getByRole("menuitem")).toHaveText([/Tag/, /Book/, /Location/]);
    await page.getByRole("menuitem", { name: "Book" }).click();
    await expect(page.getByRole("dialog").getByLabel("Book Name")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toBeHidden();

    await page.keyboard.press("Shift+Digit3");
    await expect(page.getByRole("dialog").getByLabel("Location Name")).toBeVisible();
    await page.keyboard.press("Escape");
    await page.keyboard.press("Shift+Digit1");
    await expect(page.getByRole("dialog", { name: /Tag/ })).toBeVisible();
  });

  test("entity types load after a failed request", async ({ page, request }) => {
    await setup(page, request);
    let calls = 0;
    await page.route("**/api/v1/entity-types", route =>
      calls++ === 0 ? route.fulfill({ status: 500 }) : route.fallback()
    );
    await page.goto("/home");
    await page.getByRole("button", { name: "Create", exact: true }).first().click();
    await expect(page.getByRole("menuitem")).toHaveText([/Tag/, /Item/, /Location/]);
  });

  test("search works without entity types", async ({ page, request }) => {
    await setup(page, request);
    await page.route("**/api/v1/entity-types", route => route.fulfill({ status: 500 }));
    await page.goto("/search");
    await expect(page.getByRole("heading", { name: "Tree Cabinet" })).toBeVisible();
  });
});
