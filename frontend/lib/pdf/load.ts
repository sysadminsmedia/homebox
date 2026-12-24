import type { PDFDocumentLoadingTask } from "pdfjs-dist";

export type OpenPdf = {
  task: PDFDocumentLoadingTask;
  destroy: () => Promise<void>;
};

/**
 * Starts loading a PDF with pdf.js, which is only downloaded once somebody opens one.
 *
 * The legacy build is used because the modern one needs JavaScript features that
 * browsers only a year or two old do not have.
 *
 * @param url where to fetch the PDF from
 * @param baseURL the app's base path, under which the pdf.js data files are served
 */
export async function openPdf(url: string, baseURL: string): Promise<OpenPdf> {
  const [pdfjs, { default: PdfWorker }] = await Promise.all([
    import("pdfjs-dist/legacy/build/pdf.mjs"),
    import("pdfjs-dist/legacy/build/pdf.worker.min.mjs?worker"),
  ]);

  const port = new PdfWorker();
  const worker = pdfjs.PDFWorker.create({ port });

  // Copied out of pdfjs-dist by `nitro.publicAssets` in nuxt.config.ts.
  const assets = new URL(`${baseURL.replace(/\/?$/, "/")}pdfjs/`, window.location.origin).href;
  const task = pdfjs.getDocument({
    url,
    worker,
    cMapUrl: `${assets}cmaps/`,
    iccUrl: `${assets}iccs/`,
    standardFontDataUrl: `${assets}standard_fonts/`,
    wasmUrl: `${assets}wasm/`,
  });

  return {
    task,
    destroy: async () => {
      try {
        await task.destroy();
      } finally {
        worker.destroy();
        port.terminate();
      }
    },
  };
}
