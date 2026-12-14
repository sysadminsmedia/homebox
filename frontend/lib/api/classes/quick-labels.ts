import { BaseAPI, route } from "../base";
import type { LabelmakerQuickLabelPreset, QuickLabelPreviewOut, QuickLabelRequest } from "../types/data-contracts";

export type QuickLabelOptions = Omit<Partial<QuickLabelRequest>, "entityIds" | "format">;
export type QuickLabelFileFormat = "svg" | "png" | "pdf";

/** Compact QR labels (tape printers such as Brother P-touch) rendered by the server. */
export class QuickLabelsApi extends BaseAPI {
  presets() {
    return this.http.get<LabelmakerQuickLabelPreset[]>({ url: route("/labels/quick/presets") });
  }

  /** SVG markup per label, for the on-screen preview and browser printing. */
  preview(entityIds: string[], options: QuickLabelOptions) {
    const body = { ...options, entityIds, format: "json" as const };
    return this.http.post<typeof body, QuickLabelPreviewOut>({ url: route("/labels/quick"), body });
  }

  /**
   * A downloadable file: one PDF with a page per label, or an SVG/PNG (a ZIP
   * when more than one label is rendered).
   */
  async download(entityIds: string[], format: QuickLabelFileFormat, options: QuickLabelOptions): Promise<Blob> {
    const body = { ...options, entityIds, format };
    const resp = await this.http.post<typeof body, unknown>({ url: route("/labels/quick"), body });
    if (resp.error) {
      const data = resp.data as { error?: string } | undefined;
      throw new Error(data?.error || resp.response.statusText || String(resp.status));
    }
    return resp.response.blob();
  }
}
