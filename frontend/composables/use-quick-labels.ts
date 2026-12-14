import { ref } from "vue";
import { useLocalStorage } from "@vueuse/core";
import type { QuickLabelOptions } from "~~/lib/api/classes/quick-labels";

/** Entities handed to the quick-label page by bulk actions (kept out of the URL). */
const pendingSelection = ref<string[]>([]);

/** Opens the quick-label generator for the given entities. */
export function openQuickLabels(ids: string[]) {
  pendingSelection.value = [...new Set(ids)];
  return navigateTo("/quick-labels");
}

/** Takes the entities handed over by openQuickLabels (once). */
export function takeQuickLabelSelection(): string[] {
  const ids = pendingSelection.value;
  pendingSelection.value = [];
  return ids;
}

export type QuickLabelSettings = Required<
  Pick<
    QuickLabelOptions,
    | "preset"
    | "height"
    | "width"
    | "qrSize"
    | "errorCorrection"
    | "quietZone"
    | "showName"
    | "showAssetId"
    | "fontSize"
    | "maxLength"
    | "compact"
    | "baseUrl"
    | "copies"
    | "dpi"
  >
> & { margin: number | null };

export const defaultQuickLabelSettings = (): QuickLabelSettings => ({
  preset: "ptouch_tze_12",
  height: 0,
  width: 0,
  margin: null,
  qrSize: 0,
  errorCorrection: "M",
  quietZone: 1,
  showName: true,
  showAssetId: true,
  fontSize: 0,
  maxLength: 0,
  compact: true,
  baseUrl: "",
  copies: 1,
  dpi: 360,
});

/** The generator's settings, remembered per browser. */
export function useQuickLabelSettings() {
  return useLocalStorage<QuickLabelSettings>("homebox/quick-labels/settings", defaultQuickLabelSettings(), {
    mergeDefaults: true,
  });
}

/**
 * Prints labels through the browser's print dialog. Each label becomes one
 * page sized exactly to the label (CSS named pages), which is what tape
 * printer drivers such as Brother P-touch expect.
 */
export function printQuickLabels(labels: { svg: string; width: number; height: number }[], copies = 1) {
  const sizes = new Map<string, string>();
  const pages: string[] = [];
  for (const l of labels) {
    const key = `${l.width.toFixed(2)}x${l.height.toFixed(2)}`;
    if (!sizes.has(key)) sizes.set(key, `ql${sizes.size}`);
    const name = sizes.get(key)!;
    const src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(l.svg)}`;
    for (let i = 0; i < Math.max(1, copies); i++) {
      pages.push(
        `<div class="label" style="page:${name};width:${l.width}mm;height:${l.height}mm"><img src="${src}" alt=""></div>`
      );
    }
  }
  const pageRules = [...sizes.entries()]
    .map(([key, name]) => {
      const [w, h] = key.split("x");
      return `@page ${name} { size: ${w}mm ${h}mm; margin: 0; }`;
    })
    .join("\n");
  const first = labels[0];
  const html = `<!DOCTYPE html><html><head><meta charset="utf-8"><title>Labels</title><style>
@page { size: ${first?.width ?? 50}mm ${first?.height ?? 12}mm; margin: 0; }
${pageRules}
html, body { margin: 0; padding: 0; }
.label { overflow: hidden; break-after: page; page-break-after: always; }
.label:last-child { break-after: auto; page-break-after: auto; }
.label img { display: block; width: 100%; height: 100%; }
</style></head><body>${pages.join("")}</body></html>`;

  const iframe = document.createElement("iframe");
  iframe.setAttribute("aria-hidden", "true");
  iframe.style.cssText = "position:fixed;right:0;bottom:0;width:0;height:0;border:0;visibility:hidden";
  document.body.appendChild(iframe);
  const doc = iframe.contentDocument;
  if (!doc || !iframe.contentWindow) {
    iframe.remove();
    return;
  }
  doc.open();
  doc.write(html);
  doc.close();

  const win = iframe.contentWindow;
  const images = Array.from(doc.images);
  const ready = Promise.all(
    images.map(img =>
      img.complete ? Promise.resolve() : new Promise(res => img.addEventListener("load", res, { once: true }))
    )
  );
  void ready.then(() => {
    win.focus();
    win.print();
    setTimeout(() => iframe.remove(), 60_000);
  });
}
