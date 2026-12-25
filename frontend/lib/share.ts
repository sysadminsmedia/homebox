/** The OS share sheet (Web Share API), with a plain download beside it. */
export type ShareOutcome = "shared" | "cancelled" | "blocked" | "unsupported";

export type ShareNavigator = {
  share?: (data: ShareData) => Promise<void>;
  canShare?: (data: ShareData) => boolean;
};

export function canShareFiles(files: File[], nav: ShareNavigator | undefined = globalThis.navigator): boolean {
  if (!nav?.share || !nav.canShare) return false;
  try {
    return nav.canShare({ files });
  } catch {
    return false;
  }
}

/**
 * "blocked" means the click that asked for this is too old, so the same file
 * needs another tap; "unsupported" means the caller should download instead.
 */
export async function shareFile(
  file: File,
  title: string,
  nav: ShareNavigator | undefined = globalThis.navigator
): Promise<ShareOutcome> {
  if (!canShareFiles([file], nav)) return "unsupported";
  try {
    await nav!.share!({ files: [file], title });
    return "shared";
  } catch (error) {
    const name = (error as { name?: string } | null)?.name;
    // InvalidStateError: a share sheet is already open.
    if (name === "AbortError" || name === "InvalidStateError") return "cancelled";
    return name === "NotAllowedError" ? "blocked" : "unsupported";
  }
}

export function downloadBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  // Some mobile browsers start reading the blob only after the click returns.
  setTimeout(() => URL.revokeObjectURL(url), 60_000);
}
