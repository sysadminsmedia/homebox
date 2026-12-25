/** A printable QR label: the server's QR code with a caption under it. */

export function assetUrl(origin: string, base: string, assetId: string): string {
  return `${origin}${base.replace(/\/+$/, "")}/a/${assetId}`;
}

export function qrFileName(name: string): string {
  const slug = name
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 60);
  return `${slug || "homebox"}-qr.png`;
}

export function fitText(text: string, maxWidth: number, measure: (s: string) => number): string {
  if (measure(text) <= maxWidth) return text;
  let end = text.length;
  while (end > 0 && measure(`${text.slice(0, end)}…`) > maxWidth) end--;
  return `${text.slice(0, end)}…`;
}

export async function renderQrLabel(qrImageUrl: string, lines: string[]): Promise<Blob> {
  const image = new Image();
  image.src = qrImageUrl;
  await image.decode();

  const width = image.naturalWidth;
  const fontSize = Math.round(width / 18);
  const lineHeight = Math.round(fontSize * 1.4);
  const captions = lines.filter(Boolean);
  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = image.naturalHeight + captions.length * lineHeight + fontSize;

  const ctx = canvas.getContext("2d");
  if (!ctx) throw new Error("canvas is not available");
  ctx.fillStyle = "#fff";
  ctx.fillRect(0, 0, canvas.width, canvas.height);
  ctx.drawImage(image, 0, 0);
  ctx.fillStyle = "#000";
  ctx.textAlign = "center";
  ctx.textBaseline = "top";
  captions.forEach((line, i) => {
    ctx.font = `${i === 0 ? "bold " : ""}${fontSize}px sans-serif`;
    const text = fitText(line, width - fontSize * 2, s => ctx.measureText(s).width);
    ctx.fillText(text, width / 2, image.naturalHeight + i * lineHeight);
  });

  return new Promise((resolve, reject) => {
    canvas.toBlob(blob => (blob ? resolve(blob) : reject(new Error("could not encode PNG"))), "image/png");
  });
}
