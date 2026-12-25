import type { BarcodeProduct, EntitySummary } from "./api/types/data-contracts";

/** "exact" is reserved for a stored barcode; fuzzy matching yields the others. */
export type MatchConfidence = "exact" | "likely" | "possible";

export type InventoryMatch = {
  item: EntitySummary;
  confidence: MatchConfidence;
};

const STOP_WORDS = new Set([
  "a",
  "an",
  "the",
  "of",
  "for",
  "and",
  "or",
  "with",
  "in",
  "to",
  "by",
  "pack",
  "set",
  "new",
]);

function normalize(value: string): string {
  return value.normalize("NFKD").replace(/\p{M}/gu, "").toLowerCase();
}

function words(value: string): string[] {
  return normalize(value)
    .split(/[^\p{L}\p{N}]+/u)
    .filter(Boolean);
}

function nameTokens(value: string, ignore: Set<string>): Set<string> {
  return new Set(words(value).filter(w => !STOP_WORDS.has(w) && !ignore.has(w) && (w.length > 1 || /\d/.test(w))));
}

function compact(value: string): string {
  return words(value).join("");
}

/** True when `model` appears in `text` as whole words, however it is punctuated. */
function mentionsModel(text: string, model: string): boolean {
  if (model.length < 4 || !/\d/.test(model)) return false;
  const all = words(text);
  for (let start = 0; start < all.length; start++) {
    let joined = "";
    for (let end = start; end < all.length && joined.length < model.length; end++) {
      joined += all[end];
      if (joined === model) return true;
    }
  }
  return false;
}

/** "Sony" and "Sony Corporation" are the same maker. */
function sameMaker(a: string[], b: string[]): boolean {
  if (!a.length || !b.length) return false;
  const [short, long] = a.length <= b.length ? [a, new Set(b)] : [b, new Set(a)];
  return short.every(w => long.has(w));
}

export function scoreProduct(product: BarcodeProduct, item: EntitySummary): MatchConfidence | null {
  const productMaker = words(product.manufacturer ?? "");
  const itemMaker = words(item.manufacturer ?? "");
  const nameWords = new Set(words(item.name));
  const makerMatches =
    sameMaker(productMaker, itemMaker) ||
    (!itemMaker.length && productMaker.length > 0 && productMaker.every(w => nameWords.has(w)));
  const makerConflicts = productMaker.length > 0 && itemMaker.length > 0 && !makerMatches;

  const productModel = compact(product.modelNumber ?? "");
  const itemModel = compact(item.modelNumber ?? "");
  const sameModel =
    (productModel.length >= 3 && productModel === itemModel) || mentionsModel(product.item.name ?? "", itemModel);
  const modelInText = mentionsModel(`${item.name} ${item.description}`, productModel);

  // A shared brand name alone says nothing about which product this is.
  const brands = new Set([...productMaker, ...itemMaker]);
  const a = nameTokens(item.name, brands);
  const b = nameTokens(product.item.name ?? "", brands);
  const shared = [...a].filter(w => b.has(w)).length;
  const similarity = shared ? (shared / Math.min(a.size, b.size) + (2 * shared) / (a.size + b.size)) / 2 : 0;

  if (sameModel && !makerConflicts) return "likely";
  if (modelInText && makerMatches) return "likely";
  if (shared >= 2 && !makerConflicts && (similarity >= 0.8 || (makerMatches && similarity >= 0.6))) return "likely";

  if (sameModel || modelInText) return "possible";
  if (shared >= 2 && similarity >= 0.5) return "possible";
  if (makerMatches && shared >= 1 && similarity >= 0.3) return "possible";
  return null;
}

const RANK: Record<MatchConfidence, number> = {
  exact: 0,
  likely: 1,
  possible: 2,
};

export function sortMatches(matches: InventoryMatch[]): InventoryMatch[] {
  return [...matches].sort((a, b) => RANK[a.confidence] - RANK[b.confidence] || a.item.name.localeCompare(b.item.name));
}

/** Every item any provider's product resembles, at its best confidence. */
export function rankInventory(products: BarcodeProduct[], items: EntitySummary[]): InventoryMatch[] {
  const matches: InventoryMatch[] = [];
  for (const item of items) {
    let best: MatchConfidence | null = null;
    for (const product of products) {
      const confidence = scoreProduct(product, item);
      if (confidence && (!best || RANK[confidence] < RANK[best])) best = confidence;
    }
    if (best) matches.push({ item, confidence: best });
  }
  return sortMatches(matches);
}
