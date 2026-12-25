import type { ShallowUnwrapRef } from "vue";
import type { EntitySummary } from "~/lib/api/types/data-contracts";

export type Pagination = ShallowUnwrapRef<{
  page: WritableComputedRef<number, number>;
  pageSize: ComputedRef<number>;
  totalSize: Ref<number, number>;
  setPage: (newPage: number) => void;
  /** Every item matching the listed results, on all pages. Null if they could not be loaded. */
  fetchAllMatching?: () => Promise<EntitySummary[] | null>;
}>;
