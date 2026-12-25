import { afterEach, describe, expect, test, vi } from "vitest";
import { Requests, type Exchange } from "./requests";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function listening() {
  const seen: Exchange[] = [];
  const requests = new Requests("", "secret-token");
  requests.addExchangeListener(x => seen.push(x));
  return { requests, seen };
}

describe("exchange listeners", () => {
  test("see the method, URL, duration and response", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response("{}", { headers: { "Content-Type": "application/json" } }))
    );
    const { requests, seen } = listening();
    await requests.post({ url: "/api/v1/users/login", body: { password: "hunter2" } });

    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({ method: "POST", url: "/api/v1/users/login" });
    expect(seen[0]?.response?.status).toBe(200);
    expect(seen[0]?.durationMs).toBeGreaterThanOrEqual(0);
    expect(Object.keys(seen[0]!).sort()).toEqual(["durationMs", "method", "response", "url"]);
  });

  test("see a request that never got a response, and the caller gets an error result", async () => {
    const failure = new TypeError("Failed to fetch");
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => Promise.reject(failure))
    );
    const { requests, seen } = listening();

    await expect(requests.get({ url: "/x" })).resolves.toMatchObject({ status: 0, error: true, networkError: true });
    expect(seen[0]?.error).toBe(failure);
    expect(seen[0]?.response).toBeUndefined();
  });

  test("cannot break a request by throwing", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response(null, { status: 204 }))
    );
    vi.spyOn(console, "error").mockImplementation(() => {});
    const requests = new Requests("");
    requests.addExchangeListener(() => {
      throw new Error("listener");
    });

    await expect(requests.get({ url: "/x" })).resolves.toMatchObject({ status: 204 });
  });
});
