import { BaseAPI, route } from "../base";
import type { BarcodeProduct } from "../types/data-contracts";

export type ProductSearchOptions = {
  /** Ordered provider names; omitted means every configured provider. */
  providers?: string[];
  includeImages?: boolean;
};

export function productSearchParams(productEAN: string, options: ProductSearchOptions = {}) {
  // Only defined options: an absent `providers` and an empty one differ.
  const params: Record<string, string> = { productEAN };
  if (options.providers) params.providers = options.providers.join(",");
  if (options.includeImages !== undefined) params.includeImages = String(options.includeImages);
  return params;
}

export class ProductAPI extends BaseAPI {
  searchFromBarcode(productEAN: string, signal?: AbortSignal, options?: ProductSearchOptions) {
    return this.http.get<BarcodeProduct[]>({
      url: route(`/products/search-from-barcode`, productSearchParams(productEAN, options)),
      signal,
    });
  }
}
