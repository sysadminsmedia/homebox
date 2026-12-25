import { describe, expect, test } from "vitest";
import { DEFAULT_PREFS, parsePrefs } from "./preferences";

describe("parsePrefs", () => {
  test("defaults when nothing or garbage is stored", () => {
    for (const raw of [null, "", "not json", "null", "3"]) {
      expect(parsePrefs(raw)).toEqual(DEFAULT_PREFS);
    }
  });

  test("keeps valid fields and drops wrong types", () => {
    expect(parsePrefs(JSON.stringify({ sound: false, volume: 30.4, torch: "no" }))).toEqual({
      ...DEFAULT_PREFS,
      sound: false,
      volume: 30,
    });
  });

  test("clamps the volume", () => {
    expect(parsePrefs('{"volume":900}').volume).toBe(100);
    expect(parsePrefs('{"volume":-4}').volume).toBe(0);
    expect(parsePrefs('{"volume":"50"}').volume).toBe(80);
  });
});
