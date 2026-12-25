import { themes, type DaisyTheme } from "./data/themes";

/** A stored theme choice: one theme, or following the OS light/dark appearance. */
export type ThemePreference = DaisyTheme | "system";

export const DEFAULT_SYSTEM_LIGHT_THEME: DaisyTheme = "homebox";
export const DEFAULT_SYSTEM_DARK_THEME: DaisyTheme = "night";

function themeOr(value: unknown, fallback: DaisyTheme): DaisyTheme {
  return themes.some(t => t.value === value) ? (value as DaisyTheme) : fallback;
}

/**
 * The theme to show for a stored preference. public/set-theme.js repeats this
 * before the first paint; theme.test.ts keeps the two in step.
 */
export function resolveTheme(
  preference: unknown,
  prefersDark: boolean,
  lightTheme: unknown,
  darkTheme: unknown
): DaisyTheme {
  if (preference !== "system") {
    return themeOr(preference, "homebox");
  }
  return prefersDark ? themeOr(darkTheme, DEFAULT_SYSTEM_DARK_THEME) : themeOr(lightTheme, DEFAULT_SYSTEM_LIGHT_THEME);
}

/**
 * Converts a CSS variable triplet such as "77 8% 17%" to "#rrggbb", which every
 * browser accepts as a theme-color. Returns null for anything else.
 */
export function hslTripletToHex(triplet: string): string | null {
  const match = triplet.trim().match(/^([\d.]+)(?:deg)?[\s,]+([\d.]+)%[\s,]+([\d.]+)%$/);
  if (!match) {
    return null;
  }
  const h = Number(match[1]);
  const s = Number(match[2]) / 100;
  const l = Number(match[3]) / 100;
  const a = s * Math.min(l, 1 - l);
  const channel = (n: number) => {
    const k = (n + h / 30) % 12;
    const value = l - a * Math.max(-1, Math.min(k - 3, 9 - k, 1));
    return Math.round(value * 255)
      .toString(16)
      .padStart(2, "0");
  };
  return `#${channel(0)}${channel(8)}${channel(4)}`;
}
