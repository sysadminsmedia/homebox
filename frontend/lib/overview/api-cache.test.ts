import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { expect, test } from "vitest";

// nuxt.config.ts cannot be imported here, so the pattern is read out of it.
const config = readFileSync(resolve(__dirname, "../../nuxt.config.ts"), "utf8");
const pattern = new RegExp(config.match(/urlPattern: \/(.+)\/,\n/)![1]!);

// The service worker caches by URL, and the collection travels in a header: a
// cached report would show one collection's totals under another.
test("the coverage report is never answered from the service worker cache", () => {
  expect(pattern.test("/api/v1/coverage")).toBe(false);
  expect(pattern.test("https://host/homebox/api/v1/coverage")).toBe(false);
  expect(pattern.test("/api/v1/entities?page=1")).toBe(true);
  expect(pattern.test("/api/v1/status?_probe=1")).toBe(false);
});
