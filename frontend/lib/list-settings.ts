export const PAGE_SIZES = [12, 24, 48, 96, 200, 500];

/** Choices for how long a list must be to get the A–Z jump rail; 0 is never. */
export const RAIL_THRESHOLDS = [0, 10, 25, 50, 100];

export const DEFAULT_RAIL_THRESHOLD = 25;

export function showAlphabetRail(count: number, threshold: unknown): boolean {
  // Preferences are free-form JSON on the server, so don't trust the type.
  const value =
    typeof threshold === "number" && Number.isInteger(threshold) && threshold >= 0 ? threshold : DEFAULT_RAIL_THRESHOLD;
  return value > 0 && count >= value;
}
