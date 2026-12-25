import type { AttachmentTypes } from "../api/types/non-generated";
import { categoryFor, exceedsUploadLimit } from "./media";

/**
 * - `tooLarge`: over the limit Homebox reports, so it was never sent.
 * - `rejectedTooLarge`: answered 413, possibly by a proxy with a lower limit.
 * - `failed`: anything else, including a dropped connection and a success
 *   status that did not come with the item.
 */
export type UploadFailureReason = "tooLarge" | "rejectedTooLarge" | "failed";

export type UploadFailure = { name: string; reason: UploadFailureReason };

export type UploadBatchResult = {
  uploaded: number;
  failures: UploadFailure[];
};

export type UploadBatchOptions<E> = {
  send: (file: File, type: AttachmentTypes) => Promise<{ data: E; error: boolean; status: number }>;
  /** The item as answered for each file the server stored. */
  onStored?: (entity: E) => void;
  maxUploadMB?: number | null;
  onProgress?: (current: number, total: number) => void;
};

/**
 * Whether a response body is the item. A proxy's login page answers 200 too,
 * and counting that as stored would discard the only copy of a recording.
 */
function isItem(data: unknown): boolean {
  const item = data as { id?: unknown; attachments?: unknown } | null;
  return typeof item?.id === "string" && Array.isArray(item.attachments);
}

/** Uploads files one at a time under one category, carrying on past failures. */
export async function uploadBatch<E>(
  files: File[],
  category: AttachmentTypes,
  { send, onStored, maxUploadMB, onProgress }: UploadBatchOptions<E>
): Promise<UploadBatchResult> {
  const result: UploadBatchResult = { uploaded: 0, failures: [] };

  for (const [index, file] of files.entries()) {
    onProgress?.(index + 1, files.length);

    if (exceedsUploadLimit(file.size, maxUploadMB)) {
      result.failures.push({ name: file.name, reason: "tooLarge" });
      continue;
    }

    try {
      const { data, error, status } = await send(file, categoryFor(file, category));
      if (error || !isItem(data)) {
        result.failures.push({ name: file.name, reason: status === 413 ? "rejectedTooLarge" : "failed" });
        continue;
      }
      result.uploaded++;
      onStored?.(data);
    } catch {
      // fetch rejects when the server drops the connection on an oversized body.
      result.failures.push({ name: file.name, reason: "failed" });
    }
  }

  return result;
}

type Listed = { id: string; createdAt: Date | string };

/** The attachment an upload just created, picked out of the item it answered with. */
export function newestAttachment<A extends Listed>(attachments: A[]): A | undefined {
  const age = (attachment: A) => new Date(attachment.createdAt).getTime();
  return attachments.reduce<A | undefined>(
    (newest, attachment) => (!newest || age(attachment) >= age(newest) ? attachment : newest),
    undefined
  );
}

/**
 * Adds uploads to a list a page already shows. Merging only what is new, rather
 * than taking a whole snapshot, cannot bring back something deleted meanwhile.
 */
export function withAdded<A extends { id: string }>(current: A[], added: A[]): A[] {
  const ids = new Set(added.map(attachment => attachment.id));
  return [...current.filter(attachment => !ids.has(attachment.id)), ...added];
}
