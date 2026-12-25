import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { themes } from "./data/themes";
import { hslTripletToHex, resolveTheme } from "./theme";

describe("resolveTheme", () => {
  it("keeps an explicit theme whatever the OS appearance is", () => {
    expect(resolveTheme("dracula", false, "homebox", "night")).toBe("dracula");
    expect(resolveTheme("light", true, "homebox", "night")).toBe("light");
  });

  it("follows the OS appearance for the system preference", () => {
    expect(resolveTheme("system", false, "garden", "coffee")).toBe("garden");
    expect(resolveTheme("system", true, "garden", "coffee")).toBe("coffee");
  });

  it("falls back to the defaults for missing or unknown values", () => {
    expect(resolveTheme("system", false, undefined, undefined)).toBe("homebox");
    expect(resolveTheme("system", true, undefined, "nope")).toBe("night");
    expect(resolveTheme("nope", true, undefined, undefined)).toBe("homebox");
  });
});

describe("hslTripletToHex", () => {
  it("converts theme variables", () => {
    expect(hslTripletToHex("0 0% 100%")).toBe("#ffffff");
    expect(hslTripletToHex(" 0 100% 50% ")).toBe("#ff0000");
    expect(hslTripletToHex("120 100% 25%")).toBe("#008000");
  });

  it("rejects other input", () => {
    expect(hslTripletToHex("")).toBeNull();
    expect(hslTripletToHex("red")).toBeNull();
  });
});

describe("public/set-theme.js", () => {
  const script = readFileSync(new URL("../public/set-theme.js", import.meta.url), "utf8");

  function run(stored: Record<string, unknown>, prefersDark: boolean) {
    const applied: { theme?: string; classes: string[] } = { classes: [] };
    const localStorage = { getItem: () => JSON.stringify(stored) };
    const document = {
      documentElement: {
        setAttribute: (_: string, value: string) => (applied.theme = value),
        classList: { add: (name: string) => applied.classes.push(name) },
      },
    };
    const window = { matchMedia: () => ({ matches: prefersDark }) };
    new Function("localStorage", "document", "window", "console", script)(localStorage, document, window, {
      error: () => {},
    });
    return applied;
  }

  const stored = [
    ...themes.map(t => ({ theme: t.value })),
    ...themes.map(t => ({ theme: "system", systemLightTheme: t.value, systemDarkTheme: t.value })),
    { theme: "system" },
    { theme: "system", systemLightTheme: "nope", systemDarkTheme: "nope" },
    { theme: "nope" },
  ];

  it.each([false, true])("agrees with resolveTheme (prefers dark: %s)", prefersDark => {
    for (const s of stored as Record<string, string>[]) {
      const expected = resolveTheme(s.theme, prefersDark, s.systemLightTheme, s.systemDarkTheme);
      expect(run(s, prefersDark), JSON.stringify(s)).toEqual({ theme: expected, classes: [`theme-${expected}`] });
    }
  });
});
