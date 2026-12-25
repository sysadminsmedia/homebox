export interface FeedbackPrefs {
  sound: boolean;
  /** 0-100 */
  volume: number;
  flash: boolean;
  vibrate: boolean;
  torch: boolean;
}

export const DEFAULT_PREFS: FeedbackPrefs = { sound: true, volume: 80, flash: true, vibrate: true, torch: true };

export const PREFS_KEY = "homebox:boxFinderFeedback";

export function parsePrefs(raw: string | null): FeedbackPrefs {
  const prefs = { ...DEFAULT_PREFS };
  let stored: Partial<Record<keyof FeedbackPrefs, unknown>>;
  try {
    stored = JSON.parse(raw ?? "{}") ?? {};
  } catch {
    return prefs;
  }

  for (const key of ["sound", "flash", "vibrate", "torch"] as const) {
    const value = stored[key];
    if (typeof value === "boolean") prefs[key] = value;
  }
  if (typeof stored.volume === "number" && Number.isFinite(stored.volume)) {
    prefs.volume = Math.min(100, Math.max(0, Math.round(stored.volume)));
  }
  return prefs;
}
