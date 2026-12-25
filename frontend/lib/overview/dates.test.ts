import { expect, test } from "vitest";
import { msUntilTomorrow } from "./dates";

test("msUntilTomorrow counts to the next local midnight", () => {
  expect(msUntilTomorrow(new Date(2026, 11, 31, 23, 59, 59, 0))).toBe(1000);
  expect(msUntilTomorrow(new Date(2026, 11, 24, 0, 0, 0, 0))).toBe(86_400_000);
});
