import { describe, expect, test, vi } from "vitest";
import { buildReport, PROBES, runProbe } from "./probe";

const statusProbe = PROBES[0]!;
const selfProbe = PROBES[1]!;
const COMMIT = "0123456789abcdef0123456789abcdef01234567";

function respond(body: unknown, status = 200, headers: Record<string, string> = {}) {
  return vi.fn(
    async () =>
      new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json", ...headers } })
  ) as unknown as typeof fetch;
}

const env = {
  appUrl: "https://box.example.com/",
  buildId: "abc-123",
  userAgent: "Test",
  online: true,
  serviceWorker: false,
};

describe("runProbe", () => {
  test("busts the service worker cache without showing that in the result", async () => {
    const fetch = respond({ health: true, build: {} });
    const result = await runProbe(statusProbe, { fetch });
    expect(vi.mocked(fetch).mock.calls[0]?.[0]).toMatch(/\/api\/v1\/status\?_probe=\d+$/);
    expect(result.path).toBe("/api/v1/status");
  });

  test("passes a good response and describes it without its data", async () => {
    const fetch = respond({ item: { id: "1", email: "someone@example.com" } });
    const result = await runProbe(selfProbe, { fetch });
    expect(result).toMatchObject({ status: 200, category: "ok", passed: true, detail: "fields: item" });
  });

  test.each(PROBES.map(p => [p.key, p] as const))("%s does not pass on somebody else's JSON", async (_, probe) => {
    const result = await runProbe(probe, { fetch: respond({ error: "authentication required" }) });
    expect(result).toMatchObject({ status: 200, category: "unexpected_content", passed: false });
  });

  test("does not pass on an empty answer", async () => {
    const fetch = vi.fn(async () => new Response(null, { status: 204 })) as unknown as typeof globalThis.fetch;
    await expect(runProbe(selfProbe, { fetch })).resolves.toMatchObject({
      category: "unexpected_content",
      passed: false,
    });
  });

  test("passes the list shapes the server sends", async () => {
    const page = { page: 1, pageSize: 1, total: 0, items: [] };
    for (const probe of PROBES.slice(2)) {
      const body = probe.path === "/entities" ? page : probe.key === "group" ? { id: "1" } : [{ id: "1" }];
      await expect(runProbe(probe, { fetch: respond(body) })).resolves.toMatchObject({ passed: true });
    }
  });

  test("fails a server that says it is unhealthy", async () => {
    const result = await runProbe(statusProbe, { fetch: respond({ health: false, build: {} }) });
    expect(result).toMatchObject({ category: "server_error", passed: false });
  });

  test("reports a failure with its message and no sensitive headers", async () => {
    const fetch = respond({ error: "valid authorization token is required" }, 401, { "Set-Cookie": "a=b" });
    const result = await runProbe(selfProbe, { fetch });
    expect(result).toMatchObject({ status: 401, category: "unauthorized", passed: false });
    expect(result.detail).toContain("content-type: application/json");
    expect(result.detail).not.toContain("a=b");
  });

  test("reports a request that was never answered", async () => {
    const fetch = vi.fn(async () =>
      Promise.reject(new TypeError("Failed to fetch"))
    ) as unknown as typeof globalThis.fetch;
    await expect(runProbe(selfProbe, { fetch, online: () => true })).resolves.toMatchObject({
      status: null,
      category: "network",
    });
    await expect(runProbe(selfProbe, { fetch, online: () => false })).resolves.toMatchObject({ category: "offline" });
  });

  test("gives up after the timeout", async () => {
    const fetch = ((_url: string, init: RequestInit) =>
      new Promise((_resolve, reject) => {
        init.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
      })) as unknown as typeof globalThis.fetch;
    await expect(runProbe(selfProbe, { fetch, timeoutMs: 5 })).resolves.toMatchObject({ category: "timeout" });
  });
});

describe("buildReport", () => {
  test("keeps the commit, version and build id, and includes the log", async () => {
    const status = await runProbe(statusProbe, {
      fetch: respond({ health: true, build: { version: "v0.21.0", commit: COMMIT } }),
    });
    const report = buildReport(
      [status],
      [{ id: 1, timestamp: 0, method: "GET", path: "/api/v1/tags", status: 500, durationMs: 3, outcome: "http_error" }],
      env
    );
    expect(report).toContain(COMMIT);
    expect(report).toContain("v0.21.0");
    expect(report).toContain("abc-123");
    expect(report).toContain("https://box.example.com/");
    expect(report).toContain("[PASS] GET /api/v1/status -> 200");
    expect(report).toContain("GET /api/v1/tags -> 500");
  });
});
