/** Finger travel is damped, so the indicator trails the finger. */
const DAMPING = 0.5;
export const PULL_THRESHOLD = 70;
export const PULL_MAX = 100;
// travel before a gesture is judged to be a scroll, swipe or pull
const SLOP = 8;

export type PullState = { kind: "undecided" } | { kind: "cancelled" } | { kind: "pulling"; distance: number };

/** Classifies a one-finger gesture by its offset from where it started. */
export function classifyPull(dx: number, dy: number, pulling: boolean): PullState {
  if (!pulling) {
    if (Math.abs(dx) < SLOP && Math.abs(dy) < SLOP) {
      return { kind: "undecided" };
    }
    if (dy <= 0 || Math.abs(dx) > dy) {
      return { kind: "cancelled" };
    }
  }
  return { kind: "pulling", distance: Math.min(PULL_MAX, Math.max(0, dy * DAMPING)) };
}

// Views only: a refresh on an edit page would overwrite unsaved input.
const REFRESHABLE = [
  /^\/(home|search|locations|tags|maintenance|warranties|insurance|value|box)$/,
  /^\/item\/[^/]+(\/maintenance)?$/,
  /^\/(location|tag)\/[^/]+$/,
];

export function isRefreshableRoute(path: string): boolean {
  const normalized = path.replace(/\/+$/, "");
  return REFRESHABLE.some(pattern => pattern.test(normalized));
}
