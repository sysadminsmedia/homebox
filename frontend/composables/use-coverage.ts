import { useDebounceFn } from "@vueuse/core";
import type { CoverageItem } from "~~/lib/api/types/data-contracts";
import { ServerEvent, onServerEvent } from "@/composables/use-server-events";

/** The owned items behind the insurance and warranty overviews. */
export function useCoverage() {
  const api = useUserApi();
  const items = shallowRef<CoverageItem[] | null>(null);
  const failed = ref(false);
  const money = shallowRef<(value: number) => string>(value => String(value));
  const { today, refresh: refreshToday } = useToday();

  let latest = 0;

  /** Says how this attempt went; "superseded" when a newer one took over. */
  async function load(): Promise<"ok" | "failed" | "superseded"> {
    const attempt = ++latest;
    // Not awaited: a failure to format must not stop the list. It is asked for
    // on every load so that a retry picks up the currency too.
    useFormatCurrency().then(
      format => (money.value = format),
      () => {}
    );
    refreshToday();
    try {
      const { data, error } = await api.coverage.get();
      // A slow earlier load must not overwrite a newer one.
      if (attempt !== latest) return "superseded";
      failed.value = !!error;
      if (!error) items.value = data.items;
      return error ? "failed" : "ok";
    } catch {
      // The request itself rejects when the server cannot be reached.
      if (attempt !== latest) return "superseded";
      failed.value = true;
      return "failed";
    }
  }

  onMounted(load);
  onPageRefresh(async () => {
    if ((await load()) === "failed") throw new Error("failed to reload the coverage report");
  });
  onPageVisible(load);
  // A bulk edit sends many events; one reload after them is enough.
  onServerEvent(ServerEvent.EntityMutation, useDebounceFn(load, 2000));

  return { items, failed, money, today, load };
}
