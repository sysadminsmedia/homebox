import { printBatch, type LabelImage, type Session } from "~/lib/ptouch/driver";
import { chooseDevice, openLink, usbSupported, type UsbDeviceLike } from "~/lib/ptouch/usb";

// One printer, one job: shared by every caller.
const busy = ref(false);

/** Loaded on first use, so the WASM costs nothing until someone prints. */
async function createSession(): Promise<Session> {
  const wasm = await import("~/lib/ptouch/pkg/ptouch_wasm.js");
  await wasm.default();
  return new wasm.PtouchSession() as unknown as Session;
}

async function decodeLabel(png: Blob): Promise<LabelImage> {
  const bitmap = await createImageBitmap(png);
  const { width, height } = bitmap;
  const context = new OffscreenCanvas(width, height).getContext("2d")!;
  context.drawImage(bitmap, 0, 0);
  bitmap.close();
  const { data } = context.getImageData(0, 0, width, height);
  return { rgba: new Uint8Array(data.buffer), width, height };
}

export function usePtouch() {
  /**
   * Print rendered labels on a PT-D610BT. `chooseDevice` must have been called
   * from the click that started this.
   */
  async function printLabels(options: {
    device: UsbDeviceLike;
    labels: Array<() => Promise<Blob>>;
    tapeMm: number;
    onProgress?: (printed: number, total: number) => void;
    signal?: AbortSignal;
  }) {
    if (busy.value) throw new Error("A print job is already running");
    busy.value = true;
    try {
      const session = await createSession();
      return await printBatch({
        ...options,
        session,
        open: () => openLink(options.device),
        labels: options.labels.map(render => async () => decodeLabel(await render())),
      });
    } finally {
      busy.value = false;
    }
  }

  return {
    supported: usbSupported(),
    busy: readonly(busy),
    chooseDevice,
    printLabels,
  };
}
