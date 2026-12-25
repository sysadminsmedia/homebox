import { describe, expect, test, vi } from "vitest";
import { initialState, probeServer, reduce, statusOf, type ConnectivityEvent } from "./connectivity";

const after = (...events: ConnectivityEvent[]) => statusOf(events.reduce(reduce, initialState()));

describe("connectivity state", () => {
  test("starts online", () => expect(after()).toBe("online"));
  test("tells a missing network from a missing server", () => {
    expect(after("browser-offline")).toBe("offline");
    expect(after("probe-fail", "probe-fail")).toBe("unreachable");
  });
  test("needs two failures in a row", () => {
    expect(after("probe-fail")).toBe("online");
    expect(after("probe-fail", "probe-ok", "probe-fail")).toBe("online");
  });
  test("recovers on an answer, whatever the browser says", () => {
    expect(after("probe-fail", "probe-fail", "probe-ok")).toBe("online");
    expect(after("browser-offline", "probe-ok")).toBe("online");
  });
  test("a network coming back does not by itself mean the server has", () => {
    expect(after("probe-fail", "probe-fail", "browser-offline", "browser-online")).toBe("unreachable");
  });
  test("can start unreachable, and one more failure keeps it so", () => {
    const state = initialState(true, false);
    expect(statusOf(state)).toBe("unreachable");
    expect(statusOf(reduce(state, "probe-fail"))).toBe("unreachable");
  });
});

describe("probeServer", () => {
  const answering = (response: Response) =>
    probeServer(
      vi.fn(async () => response),
      "/api/v1/status"
    );
  const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

  test("accepts HomeBox's status", async () => expect(await answering(json({ health: true }))).toBe(true));
  test("rejects a captive portal's page", async () => {
    expect(await answering(new Response("<html>Sign in to Wi-Fi</html>"))).toBe(false);
    expect(await answering(json({ ok: 1 }))).toBe(false);
  });
  test("rejects errors and failures", async () => {
    expect(await answering(json({ health: true }, 502))).toBe(false);
    expect(
      await probeServer(
        vi.fn(async () => Promise.reject(new TypeError("offline"))),
        "/x"
      )
    ).toBe(false);
  });
});
