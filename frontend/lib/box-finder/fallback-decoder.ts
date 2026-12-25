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

/**
 * [x, y, size, width, turned]: a square fraction of the frame, the most pixels
 * it is decoded at, and whether it is turned a quarter. ZXing misses some
 * perfectly sharp QR codes and reads the same pixels at another size or turned,
 * so the full frame is tried several ways; the overlapping tiles keep a
 * neighbouring label from permanently hiding the target.
 */
const PASSES = [
  [0, 0, 1, 800, false],
  [0, 0, 0.6, 800, false],
  [0, 0, 1, 800, true],
  [0.4, 0, 0.6, 800, false],
  [0, 0, 1, 240, false],
  [0, 0.4, 0.6, 800, false],
  [0, 0, 1, 160, false],
  [0.4, 0.4, 0.6, 800, false],
] as const;

/**
 * ZXing in JavaScript, for when the WASM detector cannot load. It reads one code
 * per pass, so passes rotate.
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
    const [x, y, size, maxWidth, turned] = PASSES[pass++ % PASSES.length]!;
    const sourceWidth = video.videoWidth * size;
    const sourceHeight = video.videoHeight * size;
    const scale = Math.min(1, maxWidth / sourceWidth);
    const width = Math.round(sourceWidth * scale);
    const height = Math.round(sourceHeight * scale);
    canvas.width = turned ? height : width;
    canvas.height = turned ? width : height;
    // Resizing the canvas resets its transform.
    if (turned) context.setTransform(0, 1, -1, 0, height, 0);
    context.drawImage(
      video,
      video.videoWidth * x,
      video.videoHeight * y,
      sourceWidth,
      sourceHeight,
      0,
      0,
      width,
      height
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
