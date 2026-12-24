import { afterEach, describe, expect, test } from "vitest";
import { overrideParts } from "../api/base/urls";
import { API_CACHE_PATTERN } from "./api-cache";
import { ping, pingUrl } from "./ping";

afterEach(() => overrideParts("http://localhost.com", "/api/v1", "/"));

const clock = () => {
  const times = [1000, 1042.4];
  return () => times.shift()!;
};
const respond =
  (body: unknown, status = 200) =>
  () =>
    Promise.resolve(new Response(JSON.stringify(body), { status }));

describe("pingUrl", () => {
  test("keeps the sub-path and is never served from the service worker cache", () => {
    overrideParts("http://localhost.com", "/api/v1", "/homebox/");
    expect(pingUrl(5)).toBe("/homebox/api/v1/status?ping=5");
    expect(API_CACHE_PATTERN.test(pingUrl(5))).toBe(false);
    expect(API_CACHE_PATTERN.test(`https://host${pingUrl(5)}`)).toBe(false);
  });

  test("the pattern still caches the rest of the API", () => {
    expect(API_CACHE_PATTERN.test("/api/v1/status")).toBe(true);
    expect(API_CACHE_PATTERN.test("/api/v1/entities?page=1")).toBe(true);
  });
});

describe("ping", () => {
  test("measures a healthy server", async () => {
    expect(await ping(respond({ health: true }), clock())).toEqual({
      online: true,
      latencyMs: 42,
    });
  });

  test.each([
    ["a network failure", () => Promise.reject(new TypeError("offline"))],
    ["a server error", respond({ health: true }, 500)],
    ["an unhealthy server", respond({ health: false })],
    ["a page that is not JSON", () => Promise.resolve(new Response("<html>"))],
  ])("%s is unreachable", async (_, fetchFn) => {
    expect(await ping(fetchFn, clock())).toEqual({
      online: false,
      latencyMs: null,
    });
  });
});
