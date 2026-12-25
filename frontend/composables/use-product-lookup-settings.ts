import { customRef } from "vue";
import { useLocalStorage } from "@vueuse/core";
import {
  defaultLookupSettings,
  sanitizeLookupSettings,
  type ProductLookupSettings,
} from "~/lib/product-lookup-settings";

const stored = useLocalStorage<Record<string, unknown>>("homebox/product-lookup", {});

/**
 * The signed-in user's lookup choices on this device. Kept out of the synced view
 * preferences on purpose: opting in on one device must not opt in the others.
 */
export function useProductLookupSettings() {
  const auth = useAuthContext();

  return customRef<ProductLookupSettings>((track, trigger) => ({
    get() {
      track();
      // The user is not reactive, so it is looked up on every read.
      const id = auth.user?.id;
      return id ? sanitizeLookupSettings(stored.value[id]) : defaultLookupSettings();
    },
    set(value) {
      const id = auth.user?.id;
      if (!id) return;
      stored.value = { ...stored.value, [id]: value };
      trigger();
    },
  }));
}
