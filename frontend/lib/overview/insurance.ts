import type { CoverageItem } from "../api/types/data-contracts";

export type InsuranceFilters = {
  tab: "all" | "insured" | "uninsured";
  q: string;
  sort: "desc" | "asc" | "name";
};

export function insuranceSummary(items: CoverageItem[]) {
  const out = { insuredCount: 0, insuredValue: 0, uninsuredCount: 0, uninsuredValue: 0, percentInsured: 0 };
  for (const item of items) {
    if (item.insured) {
      out.insuredCount++;
      out.insuredValue += item.value;
    } else {
      out.uninsuredCount++;
      out.uninsuredValue += item.value;
    }
  }
  // Floored, so that one uninsured item never reads as 100%.
  if (items.length > 0) out.percentInsured = Math.floor((out.insuredCount * 100) / items.length);
  return out;
}

export function filterInsurance(items: CoverageItem[], { tab, q, sort }: InsuranceFilters): CoverageItem[] {
  const query = q.trim().toLocaleLowerCase();
  const byName = (a: CoverageItem, b: CoverageItem) => a.name.localeCompare(b.name);
  return items
    .filter(item => tab === "all" || item.insured === (tab === "insured"))
    .filter(item => item.name.toLocaleLowerCase().includes(query))
    .sort((a, b) => {
      if (sort === "name") return byName(a, b);
      return (sort === "desc" ? b.value - a.value : a.value - b.value) || byName(a, b);
    });
}
