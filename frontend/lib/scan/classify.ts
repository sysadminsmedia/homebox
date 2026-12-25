/** Decides what a scanned code means. Pure, so the scanner dialog and AR mode agree. */
import { parseScanResult } from "../../composables/utils";

export type ScanTarget = { entityType: "item" | "location" | "asset" | "tag"; id: string };

const ENTITY_TYPES: Record<string, ScanTarget["entityType"]> = {
  a: "asset",
  item: "item",
  location: "location",
  tag: "tag",
};

/** Normalizes format names across engines ("DATA_MATRIX", "data_matrix", "DataMatrix", "Code 128"). */
export const normalizeFormat = (format: string) => format.toLowerCase().replace(/[-_\s]/g, "");

const PRODUCT_FORMATS = new Set(["ean13", "ean8", "upca", "upce", "upceanextension", "isbn"]);

const LINEAR_FORMATS = new Set([
  "codabar",
  "code39",
  "code39std",
  "code39ext",
  "code32",
  "pzn",
  "code93",
  "code128",
  "itf",
  "itf14",
  "databar",
  "databaromni",
  "databarstk",
  "databarstkomni",
  "databarltd",
  "databarexp",
  "databarexpstk",
  "databarexpanded",
  "databarlimited",
  "eanupc",
  "ean13",
  "ean8",
  "ean5",
  "ean2",
  "isbn",
  "upca",
  "upce",
  "upceanextension",
  "telepen",
  "telepenalpha",
  "telepennumeric",
  "dxfilmedge",
  "rss14",
  "rssexpanded",
]);

/** Symbologies without a mandatory check digit that can return partial reads when cropped. */
const UNCHECKED_LINEAR_FORMATS = new Set(["itf", "itf14", "codabar", "code39", "code39std", "code39ext", "dxfilmedge"]);

/** Symbologies with strong error correction or mandatory check digits trusted for bare numeric asset IDs. */
const CHECKED_ASSET_FORMATS = new Set([
  "qrcode",
  "qrcodemodel1",
  "qrcodemodel2",
  "microqrcode",
  "rmqrcode",
  "datamatrix",
  "aztec",
  "azteccode",
  "aztecrune",
  "pdf417",
  "compactpdf417",
  "micropdf417",
  "maxicode",
  "code128",
]);

const DASHED_ASSET_FORMATS = new Set(["code39", "code39std", "code39ext"]);

export function isProductFormat(format: string): boolean {
  return PRODUCT_FORMATS.has(normalizeFormat(format));
}

export function isLinearFormat(format: string): boolean {
  return LINEAR_FORMATS.has(normalizeFormat(format));
}

export function needsConfirmation(format: string): boolean {
  return UNCHECKED_LINEAR_FORMATS.has(normalizeFormat(format));
}

/**
 * A code holding nothing but an asset ID. Linear readers without mandatory
 * check digits (ITF especially) can produce partial numeric reads, so bare
 * digits are trusted only from symbologies that check their contents, and the
 * dashed form also from Code 39, which label templates can print.
 */
export function parseAssetId(raw: string, format: string): string | null {
  const text = raw.trim();
  const symbology = normalizeFormat(format);
  const checked = CHECKED_ASSET_FORMATS.has(symbology);
  const dashed = /^\d{3}-\d{3,}$/.test(text) && (checked || DASHED_ASSET_FORMATS.has(symbology));
  const bare = /^\d{1,6}$/.test(text) && checked;
  return (dashed || bare) && /[1-9]/.test(text) ? text : null;
}

export function stripBase(pathname: string, base: string): string {
  const prefix = base.replace(/\/+$/, "");
  if (!prefix || !pathname.toLowerCase().startsWith(prefix.toLowerCase())) return pathname;
  const rest = pathname.slice(prefix.length);
  if (rest === "") return "/";
  return rest.startsWith("/") ? rest : pathname;
}

const sanitize = (pathname: string) => pathname.replace(/[^a-zA-Z0-9-_/]/g, "");

/** Case-insensitive so uppercase-encoded codes resolve to the right entity. */
function matchEntityPath(pathname: string): ScanTarget | null {
  const match = pathname.match(/^\/(a|item|location|tag)\/([a-zA-Z0-9-_]+)/i);
  return match ? { entityType: ENTITY_TYPES[match[1]!.toLowerCase()]!, id: match[2]! } : null;
}

/** The route the scanner dialog should open, or null when the code is not a place in the app. */
export function scanDestination(raw: string, format: string, base = "/"): string | null {
  if (isProductFormat(format)) return null;

  if (raw.startsWith("/")) {
    const path = sanitize(stripBase(raw, base));
    return matchEntityPath(path) ? path : null;
  }

  const url = parseScanResult(raw);
  if (url) {
    const path = sanitize(stripBase(url.pathname, base));
    return path.startsWith("/") ? path : null;
  }

  const assetId = parseAssetId(raw, format);
  return assetId ? `/assets/${assetId}` : null;
}

/** The entity AR mode should overlay. URLs from other sites are ignored. */
export function parseHomeboxTarget(
  raw: string,
  format: string,
  { origin, base = "/" }: { origin?: string; base?: string }
): ScanTarget | null {
  let pathname = raw;
  if (!raw.startsWith("/")) {
    const url = parseScanResult(raw);
    if (!url) {
      const assetId = parseAssetId(raw, format);
      return assetId ? { entityType: "asset", id: assetId } : null;
    }
    if (url.origin !== origin) return null;
    pathname = url.pathname;
  }
  return matchEntityPath(sanitize(stripBase(pathname, base)));
}
