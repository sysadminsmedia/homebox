import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { midnightTimer } from "./midnight";

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date(2026, 11, 24, 23, 59, 0));
});
afterEach(() => {
  vi.useRealTimers();
});

test("fires once after the next local midnight, however often it is scheduled", () => {
  const callback = vi.fn();
  const timer = midnightTimer(callback);
  timer.schedule();
  timer.schedule();
  vi.advanceTimersByTime(60_000);
  expect(callback).not.toHaveBeenCalled();
  vi.advanceTimersByTime(1000);
  expect(callback).toHaveBeenCalledTimes(1);
});

// A debounced reload can outlive its page and ask for another timer.
test("stays stopped when scheduled after disposal", () => {
  const timer = midnightTimer(vi.fn());
  timer.schedule();
  timer.dispose();
  timer.schedule();
  expect(vi.getTimerCount()).toBe(0);
});
