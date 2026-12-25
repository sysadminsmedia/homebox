import { expect, test } from "vitest";
import { isApiRequest } from "../offline/sw-plugins";

const cached = (path: string) => {
  const url = new URL(path, "https://host");
  return isApiRequest({ url, request: new Request(url) });
};

test("the coverage report is never answered from the service worker cache", () => {
  expect(cached("/api/v1/coverage")).toBe(false);
  expect(cached("/homebox/api/v1/coverage")).toBe(false);
  expect(cached("/api/v1/entities?page=1")).toBe(true);
  expect(cached("/api/v1/status?_probe=1")).toBe(false);
});

test("inventory checks are never answered from the service worker cache", () => {
  expect(cached("/api/v1/products/search-from-barcode?productEAN=036000291452")).toBe(false);
  expect(cached("/api/v1/entities/fields/values?field=Product%20Barcode")).toBe(false);
  expect(cached("/api/v1/entities?includeArchived=true&live=1")).toBe(false);
  expect(cached("/api/v1/entities/abc?live=1")).toBe(false);
  expect(cached("/api/v1/entities/fields/values?field=Color")).toBe(true);
});
