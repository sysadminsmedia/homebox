export type CardSubtitleMode = "none" | "assetId" | "boxCode";

type CardItem = { assetId?: string | null; boxCode?: string | null };

/** The line under an item card's title, or null for no line at all. */
export function cardSubtitle(item: CardItem, mode: string, hideBlank: boolean): string | null {
  if (mode !== "assetId" && mode !== "boxCode") {
    return null;
  }

  let value = ((mode === "assetId" ? item.assetId : item.boxCode) ?? "").trim();
  // Asset ID zero means none has been assigned.
  if (mode === "assetId" && /^[0-]*$/.test(value)) {
    value = "";
  }

  if (value) {
    return value;
  }
  return hideBlank ? null : "—";
}
