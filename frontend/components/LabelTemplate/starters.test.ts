import { describe, expect, test } from "vitest";
import STARTERS from "./starters.json";

// Canvas coordinates are CSS pixels, rounded to whole pixels as in Canvas.vue.
const px = (mm: number) => (mm * 96) / 25.4;

describe("starter templates", () => {
  // The editor pulls anything hanging off the label back onto it when a template
  // is opened, which would move elements and mark a new template as unsaved.
  test.each(STARTERS)("$key keeps every element on the label", starter => {
    for (const object of starter.canvasData.objects) {
      expect(object.left + object.width).toBeLessThanOrEqual(Math.round(px(starter.width)));
      expect(object.top + object.height).toBeLessThanOrEqual(Math.round(px(starter.height)));
    }
  });
});
