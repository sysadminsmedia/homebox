import { useDocumentVisibility } from "@vueuse/core";
import { toDateOnlyString } from "~/lib/datelib/dateOnly";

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
  const refresh = () => {
    today.value = toDateOnlyString(new Date());
  };
  onPageVisible(refresh);
  return { today, refresh };
}
