/** Decides what a scanned code means. Pure, so the scanner dialog and AR mode agree. */
import { parseScanResult } from "../../composables/utils";

export type ScanTarget = { entityType: "item" | "location" | "asset" | "tag"; id: string };

const ENTITY_TYPES: Record<string, ScanTarget["entityType"]> = {
  a: "asset",
  item: "item",
  location: "location",
  tag: "tag",
};

/** zxing says "DATA_MATRIX", the BarcodeDetector says "data_matrix". */
const normalizeFormat = (format: string) => format.toLowerCase().replace(/[-_]/g, "");

const PRODUCT_FORMATS = new Set(["ean13", "ean8", "upca", "upce", "upceanextension"]);

export function isProductFormat(format: string): boolean {
  return PRODUCT_FORMATS.has(normalizeFormat(format));
}

/**
 * A code holding nothing but an asset ID. zxing runs its 1D readers on every
 * frame and a partial read (ITF especially) is just digits, so bare digits are
 * trusted only from symbologies that check their contents, and the dashed form
 * also from Code 39, which label templates can print.
 */
export function parseAssetId(raw: string, format: string): string | null {
  const text = raw.trim();
  const symbology = normalizeFormat(format);
  const checked = symbology === "qrcode" || symbology === "datamatrix" || symbology === "code128";
  const dashed = /^\d{3}-\d{3,}$/.test(text) && (checked || symbology === "code39");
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
