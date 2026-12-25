/** Helpers for the photos, videos and documents attached to an item. */

import { AttachmentTypes } from "../api/types/non-generated";

const VIDEO_EXTENSIONS = ["mp4", "m4v", "mov", "webm", "3gp", "3g2", "ogv"];
const IMAGE_EXTENSIONS = ["jpg", "jpeg", "png", "webp", "gif", "bmp", "tiff", "avif", "ico", "heic", "heif", "jxl"];

/** The longest clip the record / upload video flow accepts. */
export const MAX_VIDEO_SECONDS = 5 * 60;

/**
 * Types that say nothing about whether a file is a video, so its name has to.
 * Phone pickers report unknown containers as octet-stream, and the server
 * detects every Ogg file as application/ogg.
 */
const GENERIC_TYPES = ["", "application/octet-stream", "application/ogg"];

function extensionOf(name: string): string {
  const dot = name.lastIndexOf(".");
  return dot === -1 ? "" : name.slice(dot + 1).toLowerCase();
}

/** Whether an attachment is a video stored in Homebox, which the built-in player can open. */
export function isVideoAttachment(attachment: { mimeType?: string; title?: string; path?: string }): boolean {
  if (/^https?:\/\//.test(attachment.path ?? "")) {
    return false;
  }

  const mimeType = attachment.mimeType ?? "";
  if (mimeType.startsWith("video/")) {
    return true;
  }

  // Videos uploaded before the server recognised them have no real type.
  if (!GENERIC_TYPES.includes(mimeType)) {
    return false;
  }
  return VIDEO_EXTENSIONS.includes(extensionOf(attachment.title ?? ""));
}

type FileLike = { name: string; type: string };

export function isImageFile(file: FileLike): boolean {
  return (
    file.type.startsWith("image/") ||
    (GENERIC_TYPES.includes(file.type) && IMAGE_EXTENSIONS.includes(extensionOf(file.name)))
  );
}

export function isVideoFile(file: FileLike): boolean {
  return (
    file.type.startsWith("video/") ||
    (GENERIC_TYPES.includes(file.type) && VIDEO_EXTENSIONS.includes(extensionOf(file.name)))
  );
}

/** The category to store a file under: only images can be photos. */
export function categoryFor(file: FileLike, chosen: AttachmentTypes): AttachmentTypes {
  if (chosen === AttachmentTypes.Photo && !isImageFile(file)) {
    return AttachmentTypes.Attachment;
  }
  return chosen;
}

/** Whether a duration is over the limit. Unknown durations (NaN, Infinity) are let through. */
export function isVideoTooLong(seconds: number): boolean {
  // A clip stopped at five minutes is often a few frames longer.
  return Number.isFinite(seconds) && seconds > MAX_VIDEO_SECONDS + 1;
}

/**
 * Whether the server is certain to refuse a file of this size. It caps the whole
 * request at the configured limit plus 1 MiB, so anything near the limit is
 * left for the server to decide. An unknown limit rejects nothing.
 */
export function exceedsUploadLimit(bytes: number, maxUploadMB: number | null | undefined): boolean {
  if (!maxUploadMB || maxUploadMB <= 0) {
    return false;
  }
  return bytes > (maxUploadMB + 1) * 1024 * 1024;
}

export function formatDuration(seconds: number): string {
  const whole = Math.round(seconds);
  return `${Math.floor(whole / 60)}:${String(whole % 60).padStart(2, "0")}`;
}
