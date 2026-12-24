import { expect, test } from "vitest";
import { maintenanceUrgency, urgencyCounts } from "./maintenance";

const today = "2026-12-24";
const entry = (completedDate: string, scheduledDate: string) => ({ completedDate, scheduledDate });

test.each([
  [entry("", "2026-12-23"), "overdue"],
  [entry("", "2026-12-24"), "upcoming"],
  [entry("", "2027-01-01"), "upcoming"],
  [entry("2026-12-01", "2026-11-01"), "completed"],
  [entry("2027-01-01", ""), "completed"],
  [entry("0001-01-01", "2026-12-23"), "overdue"],
  [entry("", ""), "unscheduled"],
  [entry("", "0001-01-01"), "unscheduled"],
])("%o is %s", (value, expected) => {
  expect(maintenanceUrgency(value, today)).toBe(expected);
});

test("urgencyCounts tallies every class", () => {
  expect(urgencyCounts([entry("", "2026-01-01"), entry("", "2026-01-02"), entry(today, "")], today)).toEqual({
    completed: 1,
    overdue: 2,
    upcoming: 0,
    unscheduled: 0,
  });
});
