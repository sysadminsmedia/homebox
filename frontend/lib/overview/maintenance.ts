import { dateOrEmpty } from "./dates";

export type Urgency = "completed" | "overdue" | "upcoming" | "unscheduled";

type Dated = { completedDate?: Date | string | null; scheduledDate?: Date | string | null };

export function maintenanceUrgency(entry: Dated, today: string): Urgency {
  if (dateOrEmpty(entry.completedDate)) return "completed";
  const scheduled = dateOrEmpty(entry.scheduledDate);
  if (!scheduled) return "unscheduled";
  return scheduled < today ? "overdue" : "upcoming";
}

export function urgencyCounts(entries: Dated[], today: string): Record<Urgency, number> {
  const counts: Record<Urgency, number> = { completed: 0, overdue: 0, upcoming: 0, unscheduled: 0 };
  for (const entry of entries) counts[maintenanceUrgency(entry, today)]++;
  return counts;
}
