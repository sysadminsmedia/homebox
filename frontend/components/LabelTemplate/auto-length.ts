/**
 * Auto length, for continuous tape: the label is as long as its content needs,
 * with the template width as the minimum. Like the label border it lives in
 * canvasData so it travels with the design; the server renderer applies it.
 */
export const AUTO_LENGTH_KEY = "autoLength";

export function readAutoLength(canvasData: Record<string, unknown> | null | undefined): boolean {
  return canvasData?.[AUTO_LENGTH_KEY] === true;
}

/** Returns canvas data carrying the flag when it is on, and without the key otherwise. */
export function withAutoLength(canvasData: Record<string, unknown>, enabled: boolean): Record<string, unknown> {
  const { [AUTO_LENGTH_KEY]: _previous, ...rest } = canvasData;
  return enabled ? { ...rest, [AUTO_LENGTH_KEY]: true } : rest;
}
