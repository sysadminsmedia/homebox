import { onScopeDispose } from "vue";
import { toast } from "@/components/ui/sonner";
import { onReconnect } from "./use-connectivity";

/**
 * For pages whose load failed. When that was because the server is out of reach,
 * the visitor stays put and the data is fetched again once it is back.
 *
 * @returns a check to call with each load result; true if it handled the failure.
 */
export function useUnavailableOffline(refetch: () => unknown) {
  const { $i18nGlobal } = useNuxtApp();
  let stop: (() => void) | null = null;
  onScopeDispose(() => stop?.());

  return (result: { networkError?: boolean }) => {
    if (!result.networkError) return false;
    toast.error($i18nGlobal.t("offline.not_cached"), { id: "offline-not-cached" });
    stop ??= onReconnect(() => {
      stop?.();
      stop = null;
      void refetch();
    });
    return true;
  };
}
