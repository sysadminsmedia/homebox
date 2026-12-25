import type { DetectedBarcode } from "./result";

/** Extra angles beyond ZXing's built-in 90-degree rotations. */
export const DESKEW_ANGLES = [-10, 10, -15, 15] as const;
const MAX_ROTATED_PIXELS = 4_000_000;

type Point = { x: number; y: number };
export type PixelFrame = Pick<ImageData, "width" | "height" | "data">;

interface RotatedFrame {
  frame: PixelFrame;
  toOriginal(point: Point): Point;
}

/**
 * Nearest-neighbor rotation about the center with a white margin. Keep the
 * entire image (including barcode quiet zones) and do not shrink narrow bars.
 * Independent of OffscreenCanvas, so it also works with ImageData capture.
 */
export function rotateFrame(source: PixelFrame, degrees: number): RotatedFrame | null {
  const angle = (degrees * Math.PI) / 180;
  const cos = Math.cos(angle);
  const sin = Math.sin(angle);
  const width = Math.ceil(source.width * Math.abs(cos) + source.height * Math.abs(sin));
  const height = Math.ceil(source.width * Math.abs(sin) + source.height * Math.abs(cos));
  if (!width || !height || width * height > MAX_ROTATED_PIXELS) return null;

  const cx = (source.width - 1) / 2;
  const cy = (source.height - 1) / 2;
  const rx = (width - 1) / 2;
  const ry = (height - 1) / 2;
  const toOriginal = ({ x, y }: Point): Point => ({
    x: (x - rx) * cos + (y - ry) * sin + cx,
    y: -(x - rx) * sin + (y - ry) * cos + cy,
  });

  const data = new Uint8ClampedArray(width * height * 4);
  const pixels = new Uint32Array(data.buffer);
  const input = new Uint32Array(source.data.buffer, source.data.byteOffset, source.width * source.height);
  for (let y = 0; y < height; y++) {
    const start = toOriginal({ x: 0, y });
    for (let x = 0; x < width; x++) {
      const sx = Math.round(start.x + x * cos);
      const sy = Math.round(start.y - x * sin);
      pixels[y * width + x] =
        sx >= 0 && sx < source.width && sy >= 0 && sy < source.height ? input[sy * source.width + sx]! : 0xffffffff;
    }
  }

  return { frame: { data, width, height }, toOriginal };
}

/** Preserve frame coordinates for the AR scanner's overlays. */
function mapBack(barcode: DetectedBarcode, toOriginal: (point: Point) => Point): DetectedBarcode {
  const cornerPoints = barcode.cornerPoints.map(toOriginal);
  const xs = cornerPoints.map(point => point.x);
  const ys = cornerPoints.map(point => point.y);
  const x = Math.min(...xs);
  const y = Math.min(...ys);
  return {
    ...barcode,
    cornerPoints,
    boundingBox: {
      x,
      y,
      width: Math.max(...xs) - x,
      height: Math.max(...ys) - y,
    },
  };
}

/**
 * Always try the unmodified frame first. If it yields no readable code, try
 * just one extra angle, cycling over successive frames. A stationary label
 * gets all four attempts without making every camera frame five times slower.
 */
export function createDeskewReader(read: (frame: PixelFrame) => Promise<DetectedBarcode[]>) {
  let nextAngle = 0;
  return async (frame: PixelFrame): Promise<DetectedBarcode[]> => {
    const original = await read(frame);
    if (original.length) return original;
    const angle = DESKEW_ANGLES[nextAngle]!;
    nextAngle = (nextAngle + 1) % DESKEW_ANGLES.length;
    const rotated = rotateFrame(frame, angle);
    if (!rotated) return [];
    return (await read(rotated.frame)).map(barcode => mapBack(barcode, rotated.toOriginal));
  };
}
