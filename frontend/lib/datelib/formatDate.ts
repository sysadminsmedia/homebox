import { format, type Locale } from "date-fns";
import { explicitDatePattern } from "./dateFormat";

export type DateStyle = "long" | "short" | "human";

const LOCALE_PATTERNS: Record<DateStyle, string> = { human: "PPP", long: "PP", short: "P" };

/** Formats a date, optionally with its time, honouring the user's date order. */
export function formatDateValue(
  date: Date,
  style: DateStyle,
  withTime: boolean,
  preference: unknown,
  locale: Locale
): string {
  const explicit = explicitDatePattern(preference);
  if (explicit) {
    const day = format(date, explicit, { locale });
    return withTime ? `${day} ${format(date, "p", { locale })}` : day;
  }
  return format(date, LOCALE_PATTERNS[style] + (withTime ? "p" : ""), { locale });
}
