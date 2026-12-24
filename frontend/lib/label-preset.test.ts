import { describe, expect, it } from "vitest";

import { changePreset } from "./label-preset";

const presets = [
  { key: "brother_tze_12mm", height: 10.8, tapeMm: 12 },
  { key: "brother_tze_24mm", height: 18.1, tapeMm: 24 },
  { key: "brother_dk2205", height: 29 },
];
const saved = { preset: "brother_tze_12mm", width: 35, height: 10.8, dpi: 180, autoLength: false };

describe("changePreset", () => {
  it("sizes the label for the tape picked", () => {
    expect(changePreset("brother_tze_24mm", saved, presets)).toEqual({
      settings: { height: 18.1, dpi: 180 },
      autoLength: true,
      dropSheetLayout: true,
    });
  });

  it("restores the saved tape settings on picking the saved preset again", () => {
    expect(changePreset("brother_tze_12mm", saved, presets)).toEqual({
      settings: { width: 35, height: 10.8, dpi: 180 },
      autoLength: false,
      dropSheetLayout: false,
    });
  });

  it("restores a saved non-tape preset after a detour through tape", () => {
    const die = { preset: "brother_dk2205", width: 62, height: 40, dpi: 300, autoLength: false };
    expect(changePreset("brother_dk2205", die, presets)).toEqual({
      settings: { height: 40, dpi: 300 },
      autoLength: false,
      dropSheetLayout: false,
    });
  });

  it("turns auto length off for other presets", () => {
    expect(changePreset("brother_dk2205", saved, presets)).toEqual({
      settings: {},
      autoLength: false,
      dropSheetLayout: true,
    });
  });
});
