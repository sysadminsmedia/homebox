import { useDocumentVisibility } from "@vueuse/core";
import { toDateOnlyString } from "~/lib/datelib/dateOnly";
import { msUntilTomorrow } from "~~/lib/overview/dates";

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
  let timer: ReturnType<typeof setTimeout> | undefined;
  // Also reschedules: a suspended phone does not run timers on time.
  const refresh = () => {
    const now = new Date();
    today.value = toDateOnlyString(now);
    clearTimeout(timer);
    timer = setTimeout(refresh, msUntilTomorrow(now) + 1000);
  };
  onMounted(refresh);
  onUnmounted(() => clearTimeout(timer));
  onPageVisible(refresh);
  return { today, refresh };
}
