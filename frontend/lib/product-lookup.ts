import type { BarcodeProduct } from "./api/types/data-contracts";
import type { TResponse } from "./requests";

/** Why an external lookup may be incomplete. Never carries provider error text. */
export type LookupProblem = "rate-limited" | "timeout" | "unavailable" | "not-configured";

export type LookupResult = {
  products: BarcodeProduct[];
  problems: LookupProblem[];
};

export const LOOKUP_STATUS_HEADER = "X-Product-Lookup-Status";

const KNOWN: LookupProblem[] = ["rate-limited", "timeout", "unavailable", "not-configured"];

export const LOOKUP_TIMEOUT_MS = 40_000;

/**
 * Runs one provider lookup and reduces every failure to a neutral problem code.
 * Rejects only when the caller's own signal aborted it.
 */
export async function lookupProducts(
  search: (signal: AbortSignal) => Promise<TResponse<BarcodeProduct[]>>,
  signal?: AbortSignal,
  timeoutMs = LOOKUP_TIMEOUT_MS
): Promise<LookupResult> {
  const controller = new AbortController();
  let timedOut = false;
  const timer = setTimeout(() => {
    timedOut = true;
    controller.abort();
  }, timeoutMs);
  const abort = () => controller.abort();
  signal?.addEventListener("abort", abort);
  if (signal?.aborted) abort();

  try {
    const result = await search(controller.signal);
    if (result.error) {
      return {
        products: [],
        problems: [result.status === 429 ? "rate-limited" : "unavailable"],
      };
    }
    const reported = result.response?.headers.get(LOOKUP_STATUS_HEADER)?.split(",") ?? [];
    const problems = KNOWN.filter(p => reported.includes(p));
    // 204 means nothing found; any other success without a list was cut off or mangled.
    if (result.status !== 204 && !Array.isArray(result.data)) {
      return { products: [], problems: [...new Set<LookupProblem>([...problems, "unavailable"])] };
    }
    return { products: Array.isArray(result.data) ? result.data : [], problems };
  } catch (error) {
    if (signal?.aborted) throw error;
    console.error("Product lookup failed:", error);
    return { products: [], problems: [timedOut ? "timeout" : "unavailable"] };
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener("abort", abort);
  }
}
