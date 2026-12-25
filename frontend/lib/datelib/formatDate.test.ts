import { enUS } from "date-fns/locale/en-US";
import { describe, expect, it } from "vitest";
import { DATE_FORMATS, explicitDatePattern } from "./dateFormat";
import { formatDateValue } from "./formatDate";

const date = new Date(2026, 2, 7, 14, 5);

describe("formatDateValue", () => {
  it.each([
    ["YYYY-MM-DD", "2026-03-07"],
    ["MM/DD/YYYY", "03/07/2026"],
    ["DD/MM/YYYY", "07/03/2026"],
    ["DD.MM.YYYY", "07.03.2026"],
    ["MMM D, YYYY", "Mar 7, 2026"],
  ])("uses the %s order for every style", (preference, expected) => {
    for (const style of ["human", "long", "short"] as const) {
      expect(formatDateValue(date, style, false, preference, enUS)).toBe(expected);
    }
  });

  it("appends the time", () => {
    expect(formatDateValue(date, "human", true, "YYYY-MM-DD", enUS)).toBe("2026-03-07 2:05 PM");
  });

  it("follows the locale by default and for unknown values", () => {
    for (const preference of ["locale-default", undefined, "toString"]) {
      expect(formatDateValue(date, "short", false, preference, enUS)).toBe("03/07/2026");
      expect(formatDateValue(date, "human", false, preference, enUS)).toBe("March 7th, 2026");
    }
  });

  it("has a pattern for every explicit choice", () => {
    for (const preference of DATE_FORMATS) {
      expect(explicitDatePattern(preference) === null).toBe(preference === "locale-default");
    }
  });
});
