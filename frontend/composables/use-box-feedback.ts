import { onBeforeUnmount, ref, watch, type Ref } from "vue";
import { parsePrefs, PREFS_KEY, type FeedbackPrefs } from "~~/lib/box-finder/preferences";

export type TestKind = "sound" | "vibrate" | "flash" | "torch";

const MATCH_VIBRATION = [200, 80, 200, 80, 400];
const FLASH_MS = 1800;
const OTHER_FLASH_MS = 250;
/** Three pulses, 200 ms on and off: 2.5 flashes per second. */
const TORCH_PULSES = 3;
const TORCH_STEP = 200;

function loadPrefs(): FeedbackPrefs {
  try {
    return parsePrefs(localStorage.getItem(PREFS_KEY));
  } catch {
    return parsePrefs(null);
  }
}

/** Sound, vibration, screen flash and torch signals for a finding scan. */
export function useBoxFeedback(setTorch: (on: boolean) => Promise<void>, hasTorch: Ref<boolean>) {
  const prefs = ref<FeedbackPrefs>(loadPrefs());
  const flash = ref<"match" | "other" | null>(null);
  const audioReady = ref(false);
  // Not in iOS Safari.
  const canVibrate = typeof navigator !== "undefined" && typeof navigator.vibrate === "function";

  watch(
    prefs,
    value => {
      try {
        localStorage.setItem(PREFS_KEY, JSON.stringify(value));
      } catch (e) {
        console.debug("[box-finder] settings not saved", e);
      }
    },
    { deep: true }
  );

  let audio: AudioContext | null = null;
  let flashTimer: ReturnType<typeof setTimeout> | undefined;
  let torchTimers: ReturnType<typeof setTimeout>[] = [];
  /** Set for as long as a match is being announced, on whichever channels are on. */
  let celebration: ReturnType<typeof setTimeout> | undefined;

  /** Call from a user gesture: browsers keep audio suspended until then. */
  async function unlockAudio() {
    const Context =
      window.AudioContext ?? (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
    if (!Context) return;
    // Without audio the finder still works, so nothing here may throw.
    try {
      if (!audio) {
        audio = new Context();
        audio.onstatechange = () => (audioReady.value = audio?.state === "running");
      }
      // iOS also reports "interrupted" after a call or a trip to the background.
      const resumed = audio.state === "running" ? undefined : audio.resume().catch(() => {});
      audioReady.value = audio.state === "running";
      await resumed;
    } catch (e) {
      console.debug("[box-finder] no audio", e);
    }
  }

  function tone(frequency: number, delay: number, duration: number, level: number) {
    // A suspended context would hold the tone and play them all at once later.
    if (audio?.state !== "running" || !prefs.value.sound || prefs.value.volume === 0) return;
    const start = audio.currentTime + delay;
    const oscillator = audio.createOscillator();
    const gain = audio.createGain();
    oscillator.frequency.value = frequency;
    gain.gain.setValueAtTime(0.0001, start);
    gain.gain.exponentialRampToValueAtTime(level * (prefs.value.volume / 100), start + 0.01);
    gain.gain.exponentialRampToValueAtTime(0.0001, start + duration);
    oscillator.connect(gain).connect(audio.destination);
    oscillator.start(start);
    oscillator.stop(start + duration);
  }

  const chime = () => {
    tone(880, 0, 0.18, 1);
    tone(1108.7, 0.15, 0.18, 1);
    tone(1318.5, 0.3, 0.5, 1);
  };

  function vibrate(pattern: number | number[]) {
    if (canVibrate && prefs.value.vibrate) navigator.vibrate(pattern);
  }

  function showFlash(kind: "match" | "other", duration: number) {
    clearTimeout(flashTimer);
    flash.value = kind;
    flashTimer = setTimeout(() => (flash.value = null), duration);
  }

  function pulseTorch() {
    if (!hasTorch.value) return;
    for (let i = 0; i < TORCH_PULSES * 2; i++) {
      torchTimers.push(setTimeout(() => void setTorch(i % 2 === 0), i * TORCH_STEP));
    }
  }

  function stopTorch() {
    if (torchTimers.length === 0) return;
    torchTimers.forEach(clearTimeout);
    torchTimers = [];
    void setTorch(false);
  }

  function cancel() {
    clearTimeout(flashTimer);
    clearTimeout(celebration);
    celebration = undefined;
    flash.value = null;
    stopTorch();
    if (canVibrate) navigator.vibrate(0);
  }

  function match() {
    cancel();
    celebration = setTimeout(() => (celebration = undefined), FLASH_MS);
    chime();
    vibrate(MATCH_VIBRATION);
    if (prefs.value.flash) showFlash("match", FLASH_MS);
    if (prefs.value.torch) pulseTorch();
  }

  /** A label that is not the target: just enough to show it was read. */
  function other() {
    if (celebration !== undefined) return;
    tone(440, 0, 0.04, 0.35);
    vibrate(20);
    if (prefs.value.flash) showFlash("other", OTHER_FLASH_MS);
  }

  function test(kind: TestKind) {
    const unlocked = unlockAudio();
    if (kind === "sound") void unlocked.then(chime);
    else if (kind === "vibrate") vibrate(MATCH_VIBRATION);
    else if (kind === "flash") showFlash("match", FLASH_MS);
    else {
      stopTorch();
      pulseTorch();
    }
  }

  onBeforeUnmount(() => {
    cancel();
    void audio?.close();
    audio = null;
  });

  return { prefs, canVibrate, flash, audioReady, unlockAudio, match, other, test, cancel };
}
