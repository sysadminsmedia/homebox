import { describe, expect, test, vi } from "vitest";
import { API_LOG_ENABLED_KEY, createApiLog } from "./api-log";
import { buildReport } from "./probe";

function memoryStorage(initial: Record<string, string> = {}) {
  const values = new Map(Object.entries(initial));
  return {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => void values.set(key, value),
  };
}

const ok = (url: string) => ({ method: "GET", url, durationMs: 12.4, response: new Response("{}") });

function enabledLog(capacity?: number) {
  const log = createApiLog({ capacity, storage: memoryStorage() });
  log.setEnabled(true);
  return log;
}

describe("createApiLog", () => {
  test("is off by default and records nothing", () => {
    const log = createApiLog({ storage: memoryStorage() });
    log.record(ok("/api/v1/status"));
    expect(log.enabled.value).toBe(false);
    expect(log.entries.value).toEqual([]);
  });

  test("remembers the switch", () => {
    const storage = memoryStorage();
    createApiLog({ storage }).setEnabled(true);
    expect(storage.getItem(API_LOG_ENABLED_KEY)).toBe("true");
    expect(createApiLog({ storage }).enabled.value).toBe(true);
  });

  test("survives storage that throws", () => {
    const broken = () => {
      throw new Error("blocked");
    };
    const log = createApiLog({ storage: { getItem: broken, setItem: broken } });
    log.setEnabled(true);
    log.record(ok("/api/v1/status"));
    expect(log.entries.value).toHaveLength(1);
  });

  test("records a sanitized entry", () => {
    const log = enabledLog();
    log.record(ok("/api/v1/entities/x/attachments/y?attachmentToken=secret&access_token=secret"));
    expect(log.entries.value[0]).toMatchObject({ method: "GET", status: 200, durationMs: 12, outcome: "ok" });
    expect(JSON.stringify(log.entries.value)).not.toContain("secret");
  });

  test("keeps only the newest entries, newest first", () => {
    const log = enabledLog(3);
    for (let i = 1; i <= 5; i++) log.record(ok(`/api/v1/tags?page=${i}`));
    expect(log.entries.value.map(e => e.path)).toEqual([
      "/api/v1/tags?page=5",
      "/api/v1/tags?page=4",
      "/api/v1/tags?page=3",
    ]);
  });

  test("adds the error message of a failed response without consuming it", async () => {
    const log = enabledLog();
    const response = new Response(JSON.stringify({ error: "nope token=abc123" }), {
      status: 500,
      headers: { "Content-Type": "application/json" },
    });
    log.record({ method: "POST", url: "/api/v1/entities", durationMs: 1, response });
    expect(await response.json()).toHaveProperty("error");
    await vi.waitFor(() => expect(log.entries.value[0]?.error).toBe("nope token=[redacted]"));
    expect(log.entries.value[0]?.outcome).toBe("http_error");
  });

  test("keeps credentials in an error message out of the entry and the report", async () => {
    const log = enabledLog();
    const error = `bad login {"Cookie":"a=secretvalue"} password=correct horse secretvalue`;
    const response = new Response(JSON.stringify({ error }), {
      status: 400,
      headers: { "Content-Type": "application/json" },
    });
    log.record({ method: "POST", url: "/api/v1/users/login", durationMs: 1, response });
    await vi.waitFor(() => expect(log.entries.value[0]?.error).toContain("bad login"));

    const env = { appUrl: "/", buildId: "b", userAgent: "t", online: true, serviceWorker: false };
    expect(buildReport([], log.entries.value, env)).not.toContain("secretvalue");
  });

  test("tells a network failure from a cancelled request", () => {
    const log = enabledLog();
    log.record({ method: "GET", url: "/a", durationMs: 1, error: new TypeError("Failed to fetch") });
    log.record({ method: "GET", url: "/b", durationMs: 1, error: new DOMException("x", "AbortError") });
    expect(log.entries.value.map(e => e.outcome)).toEqual(["aborted", "network_error"]);
  });

  test("a late error body does not bring back a cleared entry", async () => {
    const log = enabledLog();
    log.record({ method: "GET", url: "/a", durationMs: 1, response: new Response("boom", { status: 500 }) });
    log.clear();
    await new Promise(resolve => setTimeout(resolve, 10));
    expect(log.entries.value).toEqual([]);
  });
});
