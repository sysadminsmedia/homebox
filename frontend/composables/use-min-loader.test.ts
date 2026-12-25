import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useMinLoader } from "./use-min-loader";

describe("useMinLoader", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("keeps loading true for the minimum duration", () => {
    const loading = useMinLoader(500);

    loading.value = true;
    expect(loading.value).toBe(true);

    vi.advanceTimersByTime(200);
    loading.value = false;
    expect(loading.value).toBe(true);

    vi.advanceTimersByTime(299);
    expect(loading.value).toBe(true);

    vi.advanceTimersByTime(1);
    expect(loading.value).toBe(false);
  });

  it("clears loading immediately once minimum duration has elapsed", () => {
    const loading = useMinLoader(500);

    loading.value = true;
    vi.advanceTimersByTime(600);
    loading.value = false;

    expect(loading.value).toBe(false);
  });

  it("cancels a pending hide timer when restarted", () => {
    const loading = useMinLoader(500);

    loading.value = true;
    vi.advanceTimersByTime(100);
    loading.value = false;
    expect(loading.value).toBe(true);

    vi.advanceTimersByTime(200);
    loading.value = true;

    // Original timer would have fired at t=500ms; loading must stay true.
    vi.advanceTimersByTime(300);
    expect(loading.value).toBe(true);

    // Stopping after the minimum window from the original start hides immediately.
    loading.value = false;
    expect(loading.value).toBe(false);
  });
});
