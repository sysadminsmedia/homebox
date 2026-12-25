import { describe, expect, test } from "vitest";
import { SightingTracker } from "./sightings";

const match = (value = "box") => ({ value, isMatch: true });
const other = (value: string) => ({ value, isMatch: false });

describe("SightingTracker", () => {
  test("announces a match once while it stays in view", () => {
    const tracker = new SightingTracker();
    expect(tracker.observe([match()], 0)).toBe("match");
    for (let now = 100; now <= 10_000; now += 100) {
      expect(tracker.observe([match()], now)).toBeNull();
    }
  });

  test("announces again after the target was out of view", () => {
    const tracker = new SightingTracker();
    tracker.observe([match()], 0);
    expect(tracker.observe([match()], 3000)).toBe("match");
  });

  test("two labels of the target are one sighting", () => {
    const tracker = new SightingTracker();
    expect(tracker.observe([match("qr"), match("code128")], 0)).toBe("match");
    expect(tracker.observe([match("code128")], 100)).toBeNull();
  });

  test("a match outranks other labels in the same frame", () => {
    expect(new SightingTracker().observe([other("a"), match()], 0)).toBe("match");
  });

  test("rate limits ticks and counts distinct labels", () => {
    const tracker = new SightingTracker();
    expect(tracker.observe([other("a")], 0)).toBe("other");
    expect(tracker.observe([other("b")], 100)).toBeNull();
    expect(tracker.observe([other("c")], 500)).toBe("other");
    expect(tracker.observe([other("a")], 900)).toBeNull();
    expect(tracker.checkedCount).toBe(3);
    tracker.reset();
    expect(tracker.checkedCount).toBe(0);
    expect(tracker.observe([other("a")], 901)).toBe("other");
  });
});
