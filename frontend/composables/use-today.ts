import { useDocumentVisibility } from "@vueuse/core";
import { toDateOnlyString } from "~/lib/datelib/dateOnly";
import { midnightTimer } from "~~/lib/overview/midnight";

/**
 * Calls back when the page comes back into view. A phone can keep an installed
 * app suspended for days, and events sent meanwhile are not replayed.
 */
export function onPageVisible(callback: () => void) {
  const visibility = useDocumentVisibility();
  watch(visibility, value => {
    if (value === "visible") callback();
  });
}

/** Today's local date as YYYY-MM-DD. Call refresh when new data arrives. */
export function useToday() {
  const today = ref(toDateOnlyString(new Date()));
  const midnight = midnightTimer(() => refresh());
  // Also reschedules: a suspended phone does not run timers on time.
  function refresh() {
    today.value = toDateOnlyString(new Date());
    midnight.schedule();
  }
  onMounted(refresh);
  onUnmounted(midnight.dispose);
  onPageVisible(refresh);
  return { today, refresh };
}
