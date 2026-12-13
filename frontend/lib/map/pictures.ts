// Picture files the map takes from a computer or from HomeBox: what kind each is from its first bytes (HomeBox and some
// browsers label an SVG as text), its proportions, and its bytes as a data: URL, which an <image> draws without
// running anything in it and which needs no freeing.

/** A file's bytes as a data: URL. */
export async function dataUrl(b: Blob, type = b.type || "application/octet-stream"): Promise<string> {
  const bytes = new Uint8Array(await b.arrayBuffer());
  let s = "";
  for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return `data:${type};base64,${btoa(s)}`;
}

/** What a picture file is, from its first bytes: HomeBox and some browsers label an SVG as text. */
export async function pictureType(b: Blob): Promise<string | null> {
  const head = new Uint8Array(await b.slice(0, 12).arrayBuffer());
  if (head[0] === 0x89 && head[1] === 0x50) return "image/png";
  if (head[0] === 0xff && head[1] === 0xd8) return "image/jpeg";
  if (head[0] === 0x47 && head[1] === 0x49) return "image/gif";
  if (String.fromCharCode(...head.subarray(8, 12)) === "WEBP") return "image/webp";
  return startsWithSvgRoot(await b.slice(0, 65536).text()) ? "image/svg+xml" : null;
}

/**
 * Whether text opens with an <svg> element, after an optional XML declaration, comments and a doctype. One pass over the
 * text with indexOf, so a file full of comments cannot make it slow (a regex with a repeated comment group can).
 */
export function startsWithSvgRoot(text: string): boolean {
  const lower = text.toLowerCase();
  let i = 0;
  const skipSpace = () => {
    while (i < lower.length && /\s/.test(lower[i]!)) i++;
  };
  // Skips a markup block that starts with `open` and ends at the next `close`; false when it never ends.
  const skip = (open: string, close: string): boolean => {
    const end = lower.indexOf(close, i + open.length);
    if (end < 0) return false;
    i = end + close.length;
    skipSpace();
    return true;
  };
  skipSpace();
  if (lower.startsWith("<?xml", i) && !skip("<?xml", ">")) return false;
  while (lower.startsWith("<!--", i)) {
    if (!skip("<!--", "-->")) return false;
  }
  if (lower.startsWith("<!doctype", i) && !skip("<!doctype", ">")) return false;
  return lower.startsWith("<svg", i) && /[\s>]/.test(lower[i + 4] ?? "");
}

/** A picture's pixel size from its file's header (PNG, GIF, JPEG, WebP), or null when it can't be read there. */
export function headerSize(b: Uint8Array): { w: number; h: number } | null {
  const v = new DataView(b.buffer, b.byteOffset, b.byteLength);
  const ok = (w: number, h: number) => (w > 0 && h > 0 ? { w, h } : null);
  if (b.length >= 24 && b[0] === 0x89 && b[1] === 0x50) return ok(v.getUint32(16), v.getUint32(20));
  if (b.length >= 10 && b[0] === 0x47 && b[1] === 0x49) return ok(v.getUint16(6, true), v.getUint16(8, true));
  if (b.length >= 30 && String.fromCharCode(...b.subarray(8, 12)) === "WEBP") {
    const chunk = String.fromCharCode(...b.subarray(12, 16));
    if (chunk === "VP8X") return ok(1 + (v.getUint32(24, true) & 0xffffff), 1 + (v.getUint32(27, true) & 0xffffff));
    if (chunk === "VP8 ") return ok(v.getUint16(26, true) & 0x3fff, v.getUint16(28, true) & 0x3fff);
    if (chunk === "VP8L") {
      const bits = v.getUint32(21, true);
      return ok((bits & 0x3fff) + 1, ((bits >> 14) & 0x3fff) + 1);
    }
  }
  if (b[0] === 0xff && b[1] === 0xd8) {
    // A JPEG's size is in its start-of-frame segment (C0 to CF, but not C4, C8 or CC).
    let i = 2;
    while (i + 9 < b.length && b[i] === 0xff) {
      const m = b[i + 1]!;
      if (m >= 0xc0 && m <= 0xcf && m !== 0xc4 && m !== 0xc8 && m !== 0xcc)
        return ok(v.getUint16(i + 7), v.getUint16(i + 5));
      i += 2 + v.getUint16(i + 2);
    }
  }
  return null;
}

/** A picture's width over its height: an SVG's from its viewBox or size, any other from its header or the browser. */
export async function aspectOf(b: Blob, type: string, url: string): Promise<number> {
  if (type === "image/svg+xml") {
    const root = new DOMParser().parseFromString(await b.text(), "image/svg+xml").documentElement;
    const box = (root.getAttribute("viewBox") ?? "").split(/[\s,]+/).map(Number);
    const w = box.length === 4 ? box[2]! : parseFloat(root.getAttribute("width") ?? "");
    const h = box.length === 4 ? box[3]! : parseFloat(root.getAttribute("height") ?? "");
    return w > 0 && h > 0 ? w / h : 1;
  }
  const size = headerSize(new Uint8Array(await b.slice(0, 64 * 1024).arrayBuffer()));
  if (size) return size.w / size.h;
  if (typeof Image === "undefined") return 1;
  return await new Promise<number>(ok => {
    const img = new Image();
    const done = (n: number) => ok(Number.isFinite(n) && n > 0 ? n : 1);
    img.onload = () => done(img.naturalWidth / img.naturalHeight);
    img.onerror = () => done(1);
    setTimeout(() => done(1), 3000);
    img.src = url;
  });
}

/** A data: URL's bytes back as a file. */
export function blobOf(url: string): Blob {
  const m = /^data:([^;,]*)(;base64)?,(.*)$/s.exec(url);
  if (!m) return new Blob([]);
  if (!m[2]) return new Blob([decodeURIComponent(m[3]!)], { type: m[1] });
  const text = atob(m[3]!);
  const bytes = new Uint8Array(text.length);
  for (let i = 0; i < text.length; i++) bytes[i] = text.charCodeAt(i);
  return new Blob([bytes], { type: m[1] });
}

/** A picture file as a data: URL with its proportions, or null when it is not a picture the map can draw. */
export async function readPicture(b: Blob): Promise<{ url: string; aspect: number } | null> {
  const type = await pictureType(b);
  if (!type) return null;
  const url = await dataUrl(b, type);
  return { url, aspect: await aspectOf(b, type, url) };
}
