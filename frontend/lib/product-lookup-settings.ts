/** Provider names as the server knows them. */
export const PRODUCT_PROVIDERS = [
  "upcitemdb.com",
  "barcodespider.com",
  "discogs.com",
  "openfoodfacts.org",
  "openbeautyfacts.org",
  "openproductsfacts.org",
] as const;

export type ProviderId = (typeof PRODUCT_PROVIDERS)[number];

export type ProductLookupSettings = {
  /** Nothing is sent to a product database until the user turns this on. */
  external: boolean;
  images: boolean;
  /** In the order their results are listed. */
  providers: { id: ProviderId; enabled: boolean }[];
};

export function defaultLookupSettings(): ProductLookupSettings {
  return {
    external: false,
    images: false,
    providers: PRODUCT_PROVIDERS.map(id => ({ id, enabled: true })),
  };
}

/** Reads stored settings, dropping unknown providers and adding missing ones. */
export function sanitizeLookupSettings(stored: unknown): ProductLookupSettings {
  const settings = defaultLookupSettings();
  if (!stored || typeof stored !== "object") return settings;
  const value = stored as Partial<ProductLookupSettings>;
  settings.external = value.external === true;
  settings.images = value.images === true;
  if (!Array.isArray(value.providers)) return settings;

  const providers: ProductLookupSettings["providers"] = [];
  for (const entry of value.providers) {
    const known = settings.providers.find(p => p.id === entry?.id);
    if (known && !providers.some(p => p.id === known.id)) {
      providers.push({ id: known.id, enabled: entry.enabled === true });
    }
  }
  settings.providers = [...providers, ...settings.providers.filter(p => !providers.some(q => q.id === p.id))];
  return settings;
}

export function moveProvider(
  providers: ProductLookupSettings["providers"],
  index: number,
  delta: -1 | 1
): ProductLookupSettings["providers"] {
  const target = index + delta;
  if (index < 0 || index >= providers.length || target < 0 || target >= providers.length) return providers;
  const next = [...providers];
  [next[index], next[target]] = [next[target]!, next[index]!];
  return next;
}

export function enabledProviders(settings: ProductLookupSettings): ProviderId[] {
  return settings.providers.filter(p => p.enabled).map(p => p.id);
}
