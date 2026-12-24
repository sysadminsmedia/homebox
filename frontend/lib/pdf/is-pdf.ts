/** Whether an attachment is a PDF stored in Homebox, which the built-in viewer can open. */
export function isPdfAttachment(attachment: { mimeType?: string; path?: string }): boolean {
  if (/^https?:\/\//.test(attachment.path ?? "")) {
    return false;
  }
  return attachment.mimeType === "application/pdf";
}
