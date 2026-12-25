import {
  BarcodeFormat,
  BinaryBitmap,
  DecodeHintType,
  HTMLCanvasElementLuminanceSource,
  HybridBinarizer,
  MultiFormatReader,
} from "@zxing/library";

const FORMATS = [
  BarcodeFormat.QR_CODE,
  BarcodeFormat.DATA_MATRIX,
  BarcodeFormat.CODE_128,
  BarcodeFormat.CODE_39,
  BarcodeFormat.CODE_93,
  BarcodeFormat.CODABAR,
  BarcodeFormat.ITF,
  BarcodeFormat.EAN_13,
  BarcodeFormat.EAN_8,
  BarcodeFormat.UPC_A,
  BarcodeFormat.UPC_E,
];

/** Full frame, then four overlapping tiles: [x, y, size] as fractions. */
const REGIONS = [
  [0, 0, 1],
  [0, 0, 0.6],
  [0.4, 0, 0.6],
  [0, 0.4, 0.6],
  [0.4, 0.4, 0.6],
] as const;

/** Keeps a pass cheap enough for a phone's main thread. */
const MAX_WIDTH = 800;

/**
 * ZXing in JavaScript, for when the WASM detector cannot load. It reads one code
 * per pass, so passes rotate over the frame and a neighbouring label cannot
 * permanently hide the target.
 */
export function createFallbackDecoder(): (video: HTMLVideoElement) => string[] {
  const reader = new MultiFormatReader();
  const hints = new Map<DecodeHintType, unknown>([
    [DecodeHintType.POSSIBLE_FORMATS, FORMATS],
    [DecodeHintType.TRY_HARDER, true],
  ]);
  reader.setHints(hints);

  const canvas = document.createElement("canvas");
  const context = canvas.getContext("2d", { willReadFrequently: true });
  let pass = 0;

  return video => {
    if (!context || !video.videoWidth) return [];
    const [x, y, size] = REGIONS[pass++ % REGIONS.length]!;
    const width = video.videoWidth * size;
    const height = video.videoHeight * size;
    const scale = Math.min(1, MAX_WIDTH / width);
    canvas.width = Math.round(width * scale);
    canvas.height = Math.round(height * scale);
    context.drawImage(
      video,
      video.videoWidth * x,
      video.videoHeight * y,
      width,
      height,
      0,
      0,
      canvas.width,
      canvas.height
    );

    try {
      const bitmap = new BinaryBitmap(new HybridBinarizer(new HTMLCanvasElementLuminanceSource(canvas)));
      return [reader.decodeWithState(bitmap).getText()];
    } catch {
      // Nothing readable in this region.
      return [];
    }
  };
}
