import { msUntilTomorrow } from "./dates";

/** Calls back just after the next local midnight, until disposed of. */
export function midnightTimer(callback: () => void) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let disposed = false;
  return {
    schedule() {
      if (disposed) return;
      clearTimeout(timer);
      // A second late, so that an early timer still lands in the new day.
      timer = setTimeout(callback, msUntilTomorrow(new Date()) + 1000);
    },
    dispose() {
      disposed = true;
      clearTimeout(timer);
    },
  };
}
