import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { CONFIRM_DELAY_MS, createMonitor, OFFLINE_INTERVAL_MS, STALE_PROBE_MS } from "./monitor";

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

function monitor(options: { visible?: () => boolean; online?: boolean } = {}) {
  const server = { up: true };
  const probe = vi.fn(async () => server.up);
  const changes: string[] = [];
  const m = createMonitor({
    probe,
    browserOnline: () => options.online ?? true,
    visible: options.visible ?? (() => true),
    onChange: status => changes.push(status),
  });
  return { m, server, probe, changes };
}

describe("connectivity monitor", () => {
  test("confirms a failure shortly before believing it, then notices recovery", async () => {
    const { m, server, probe, changes } = monitor();
    server.up = false;
    await m.check();
    expect(m.status()).toBe("online");

    await vi.advanceTimersByTimeAsync(CONFIRM_DELAY_MS);
    expect(m.status()).toBe("unreachable");

    server.up = true;
    await vi.advanceTimersByTimeAsync(OFFLINE_INTERVAL_MS);
    expect(changes).toEqual(["unreachable", "online"]);
    expect(probe).toHaveBeenCalledTimes(3);
  });

  test("shares one probe between concurrent callers", async () => {
    const { m, probe } = monitor();
    await Promise.all([m.check(), m.check()]);
    m.reportFailure();
    await m.check();
    expect(probe).toHaveBeenCalledTimes(2);
  });

  test("does not probe in the background", async () => {
    let visible = false;
    const { m, probe } = monitor({ visible: () => visible });
    await m.check();
    await vi.advanceTimersByTimeAsync(600_000);
    expect(probe).toHaveBeenCalledTimes(1);

    visible = true;
    m.visibilityChanged();
    expect(probe).toHaveBeenCalledTimes(2);
  });

  test("ignores probes starved by an upload", async () => {
    const { m, server } = monitor();
    server.up = false;
    m.uploadStarted();
    await m.check();
    await m.check();
    expect(m.status()).toBe("online");
  });

  test("refuses at once on old news, and looks again", async () => {
    const { m, server, probe } = monitor();
    server.up = false;
    await m.check();
    await m.check();
    expect(m.writesBlocked()).toBe(true);
    const probes = probe.mock.calls.length;

    server.up = true;
    vi.setSystemTime(Date.now() + STALE_PROBE_MS + 1);
    // This attempt is still refused; it only sets off another look.
    expect(m.writesBlocked()).toBe(true);
    expect(probe).toHaveBeenCalledTimes(probes + 1);
    await vi.advanceTimersByTimeAsync(0);
    expect(m.writesBlocked()).toBe(false);
  });

  test("refuses at once with no network", async () => {
    const { m, probe } = monitor({ online: false });
    expect(m.writesBlocked()).toBe(true);
    expect(probe).not.toHaveBeenCalled();
  });
});
