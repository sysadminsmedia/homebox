import type { Page } from "@playwright/test";
import { expect, test } from "@playwright/test";

// A new user for each test gives it a collection of its own, so parallel
// browser runs do not add to each other's totals.
async function registerAndLogin(page: Page) {
  const email = `value-${Date.now()}-${Math.random().toString(36).slice(2)}@example.com`;
  const password = "correct horse battery staple";

  const registered = await page.request.post("/api/v1/users/register", {
    data: { name: "Value Test", email, password, token: "" },
  });
  expect(registered.ok()).toBeTruthy();

  await page.goto("/");
  await page.fill("input[type='text']", email);
  await page.fill("input[type='password']", password);
  await page.click("button[type='submit']");
  await expect(page).toHaveURL("/home");
}

async function createValuedItem(page: Page, name: string, value: number) {
  const tag = await page.request.post("/api/v1/tags", {
    data: { name: "Runabouts", description: "", color: "", icon: "" },
  });
  expect(tag.ok()).toBeTruthy();
  const tagId: string = (await tag.json()).id;

  const created = await page.request.post("/api/v1/entities", {
    data: { name, description: "", quantity: 1, tagIds: [tagId] },
  });
  expect(created.ok()).toBeTruthy();
  const item = await created.json();

  const updated = await page.request.put(`/api/v1/entities/${item.id}`, {
    data: {
      id: item.id,
      name,
      description: "",
      quantity: 1,
      tagIds: [tagId],
      entityTypeId: item.entityType.id,
      estimatedMarketValue: value,
      estimatedMarketValueDate: "2026-01-15",
    },
  });
  expect(updated.ok()).toBeTruthy();
  return tagId;
}

const card = (page: Page, title: string) => page.getByTestId(`value-card-${title}`);

test("the Value page totals items and follows the vehicle checkbox", async ({ page }) => {
  await registerAndLogin(page);
  const tagId = await createValuedItem(page, "Old Dinghy", 4321);

  await page.getByRole("link", { name: "Value", exact: true }).click();
  await expect(page).toHaveURL("/value");
  await expect(page.getByRole("row", { name: /Old Dinghy/ })).toContainText("4,321");
  await expect(card(page, "total")).toContainText("4,321");
  await expect(card(page, "household")).toContainText("4,321");
  await expect(card(page, "vehicles")).not.toContainText("4,321");

  await page.goto(`/tag/${tagId}`);
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await page.getByRole("checkbox", { name: "Counts as a vehicle" }).click();
  await page.getByRole("button", { name: "Update", exact: true }).click();
  await expect(page.getByRole("dialog")).toBeHidden();

  await page.goto("/value");
  await expect(card(page, "vehicles")).toContainText("4,321");
  await expect(card(page, "household")).not.toContainText("4,321");
});

test("the Value page explains a collection with no estimates", async ({ page }) => {
  await registerAndLogin(page);
  await page.goto("/value");
  await expect(page.getByText("No items yet.")).toBeVisible();
  await expect(page.getByText("No matching items.")).toBeHidden();

  const created = await page.request.post("/api/v1/entities", {
    data: { name: "Unpriced", description: "", quantity: 1 },
  });
  expect(created.ok()).toBeTruthy();
  await page.reload();
  await expect(page.getByText("No market value estimates yet.")).toBeVisible();
});

test("the Value page offers a retry when the server cannot be reached", async ({ page }) => {
  await registerAndLogin(page);
  await page.route("**/api/v1/value", route => route.abort());
  await page.goto("/value");
  await expect(page.getByRole("alert")).toContainText("Could not load the value report.");

  await page.unroute("**/api/v1/value");
  await page.getByRole("button", { name: "Retry" }).click();
  await expect(page.getByText("No items yet.")).toBeVisible();
});

test("retrying after an outage also restores the currency format", async ({ page }) => {
  await registerAndLogin(page);
  await createValuedItem(page, "Old Dinghy", 4321);
  // A cold load with the server down: neither the report nor the currency arrives.
  await page.route("**/api/v1/{value,groups,groups/**,currency,currencies}", route => route.abort());
  await page.goto("/value");
  await expect(page.getByRole("alert")).toBeVisible();

  await page.unrouteAll();
  await page.getByRole("button", { name: "Retry" }).click();
  await expect(card(page, "total")).toContainText("$4,321");
});
