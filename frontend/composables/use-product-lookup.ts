import { lookupProducts } from "~/lib/product-lookup";
import { enabledProviders } from "~/lib/product-lookup-settings";

/** External product lookup with the user's provider choices. Callers check `external`. */
export function useProductLookup() {
  const api = useUserApi();
  const settings = useProductLookupSettings();

  function lookup(code: string, signal: AbortSignal, includeImages: boolean) {
    const providers = enabledProviders(settings.value);
    return lookupProducts(s => api.products.searchFromBarcode(code, s, { providers, includeImages }), signal);
  }

  return { settings, lookup };
}
