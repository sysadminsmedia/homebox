import { afterEach, describe, expect, test, vi } from "vitest";
import { ref } from "vue";
import { PREFS_KEY } from "~~/lib/box-finder/preferences";
import { useBoxFeedback } from "./use-box-feedback";

function setup(prefs: object) {
  const vibrate = vi.fn();
  vi.stubGlobal("navigator", { vibrate });
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => (key === PREFS_KEY ? JSON.stringify(prefs) : null),
    setItem: () => {},
  });
  return { vibrate, feedback: useBoxFeedback(async () => {}, ref(false)) };
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("useBoxFeedback", () => {
  test("another label does not interrupt a celebration without a flash", () => {
    vi.useFakeTimers();
    const { vibrate, feedback } = setup({ flash: false });
    feedback.match();
    vibrate.mockClear();
    feedback.other();
    expect(vibrate).not.toHaveBeenCalled();
    vi.advanceTimersByTime(2000);
    feedback.other();
    expect(vibrate).toHaveBeenCalledWith(20);
  });

  test("nothing is queued while audio is suspended", async () => {
    const createOscillator = vi.fn();
    const { feedback } = setup({});
    class AudioContext {
      state = "suspended";
      createOscillator = createOscillator;
      resume = () => new Promise<void>(() => {});
    }
    vi.stubGlobal("window", { AudioContext });
    void feedback.unlockAudio();
    feedback.other();
    feedback.match();
    expect(createOscillator).not.toHaveBeenCalled();
    feedback.cancel();
  });

  test("audio that cannot start is not an error", async () => {
    const { feedback } = setup({});
    function AudioContext() {
      throw new Error("no audio hardware");
    }
    vi.stubGlobal("window", { AudioContext });
    await expect(feedback.unlockAudio()).resolves.toBeUndefined();
  });
});
