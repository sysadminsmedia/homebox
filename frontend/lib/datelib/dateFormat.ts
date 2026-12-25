/** Date orders a user can pick; "locale-default" follows the date locale. */
export const DATE_FORMATS = [
  "locale-default",
  "YYYY-MM-DD",
  "MM/DD/YYYY",
  "DD/MM/YYYY",
  "DD.MM.YYYY",
  "MMM D, YYYY",
] as const;

export type DateFormatPreference = (typeof DATE_FORMATS)[number];

// date-fns tokens for each explicit choice
const PATTERNS: Record<Exclude<DateFormatPreference, "locale-default">, string> = {
  "YYYY-MM-DD": "yyyy-MM-dd",
  "MM/DD/YYYY": "MM/dd/yyyy",
  "DD/MM/YYYY": "dd/MM/yyyy",
  "DD.MM.YYYY": "dd.MM.yyyy",
  "MMM D, YYYY": "MMM d, yyyy",
};

/** The date-fns pattern of an explicit choice, or null to use the locale's own. */
export function explicitDatePattern(preference: unknown): string | null {
  return typeof preference === "string" && Object.hasOwn(PATTERNS, preference)
    ? PATTERNS[preference as keyof typeof PATTERNS]
    : null;
}
