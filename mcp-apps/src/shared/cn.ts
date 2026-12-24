import { type ClassValue, clsx } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

export function formatMoney(value: number, currency = "USD"): string {
  const code = currency && currency.length === 3 ? currency.toUpperCase() : "USD";
  try {
    return new Intl.NumberFormat(undefined, {
      style: "currency",
      currency: code,
      maximumFractionDigits: 2,
    }).format(value ?? 0);
  } catch {
    return `${code} ${(value ?? 0).toFixed(2)}`;
  }
}

export function buildHomeboxItemUrl(webUrl: string, appBase: string, id: string, isLocation = false): string {
  const base = webUrl.replace(/\/+$/, "");
  const normalizedAppBase = appBase && appBase !== "/" ? `/${appBase.replace(/^\/+|\/+$/g, "")}` : "";
  const kind = isLocation ? "location" : "item";
  return `${base}${normalizedAppBase}/${kind}/${encodeURIComponent(id)}`;
}
