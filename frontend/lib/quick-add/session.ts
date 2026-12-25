// Pure logic of the Quick Add workflow. No Nuxt auto-imports, so that it can be unit tested.
import type { PhotoPreview } from "../../components/Form/photo-uploader";
import type { EntityCreate } from "../api/types/data-contracts";

export const MAX_PHOTOS = 5;
/** Stored data, so deliberately not translated. */
export const FOLLOW_UP_TAG = "Quick Add";
export const BOX_CODE_FIELD = "Box Code";

export const LOOKUP_TIMEOUT_MS = 30_000;
export const CREATE_TIMEOUT_MS = 60_000;
export const UPLOAD_TIMEOUT_MS = 120_000;

/** The server limits both of these in bytes, not characters. */
const MAX_NAME_BYTES = 255;
const MAX_BOX_CODE_BYTES = 500;
const MAX_NUMBER = 999_999_999;

export type DraftPhoto = PhotoPreview & { id: string };

export interface SessionConfig {
  baseName: string;
  nextNumber: number;
  locationId: string;
  tagIds: string[];
  boxCode: string;
  followUpTag: boolean;
}

/** Left behind while a save is under way, so that a reload cannot silently lose track of it. */
export type PendingSave =
  | { stage: "creating"; name: string; number: number }
  | { stage: "uploading"; name: string; number: number; itemId: string };

/** An item that was created, but not with all of its photos. */
export interface UploadReport {
  saveId: string;
  itemId: string;
  name: string;
  failedNames: string[];
}

export interface Session {
  active: boolean;
  config: SessionConfig;
  pending: Record<string, PendingSave>;
  reports: UploadReport[];
  /**
   * The user's recent answers about unconfirmed items (true: it exists). The tab that
   * holds the photos of a save may not be the one that was asked.
   */
  settled: Record<string, boolean>;
}

export type SessionProblem = "name_required" | "name_too_long" | "number" | "location" | "box_code_too_long";

export const emptySession = (): Session => ({
  active: false,
  config: { baseName: "", nextNumber: 1, locationId: "", tagIds: [], boxCode: "", followUpTag: false },
  pending: {},
  reports: [],
  settled: {},
});

const bytes = (value: string) => new TextEncoder().encode(value).length;

export const itemName = (baseName: string, number: number) => `${baseName.trim()} ${number}`;

export function sessionProblem(config: SessionConfig): SessionProblem | null {
  if (!config.baseName.trim()) return "name_required";
  if (!Number.isInteger(config.nextNumber) || config.nextNumber < 0 || config.nextNumber > MAX_NUMBER) return "number";
  if (bytes(itemName(config.baseName, config.nextNumber)) > MAX_NAME_BYTES) return "name_too_long";
  if (!config.locationId) return "location";
  if (bytes(config.boxCode.trim()) > MAX_BOX_CODE_BYTES) return "box_code_too_long";
  return null;
}

export function buildItemPayload(config: SessionConfig, entityTypeId: string, tagIds: string[]): EntityCreate {
  const boxCode = config.boxCode.trim();

  return {
    name: itemName(config.baseName, config.nextNumber),
    description: "",
    quantity: 1,
    parentId: config.locationId,
    entityTypeId,
    tagIds: [...new Set(tagIds)],
    fields: boxCode
      ? [
          {
            id: "00000000-0000-0000-0000-000000000000",
            type: "text",
            name: BOX_CODE_FIELD,
            textValue: boxCode,
            numberValue: 0,
            booleanValue: false,
            timeValue: "",
          },
        ]
      : [],
  };
}

interface Reply {
  refused?: boolean;
  status: number;
  error: boolean;
  data: unknown;
}

/** Aborts the request after `ms`, so that nothing keeps running once an outcome is reported. */
async function abortAfter<T>(ms: number, request: (signal: AbortSignal) => Promise<T>): Promise<T> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), ms);
  try {
    return await request(controller.signal);
  } finally {
    clearTimeout(timer);
  }
}

/** For requests that change nothing, or are safe to repeat, and can just be abandoned. */
export async function within<T>(ms: number, promise: Promise<T>): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    return await Promise.race([
      promise,
      new Promise<never>((_, reject) => {
        timer = setTimeout(() => reject(new Error("timed out")), ms);
      }),
    ]);
  } finally {
    clearTimeout(timer);
  }
}

export type CreateOutcome = { kind: "saved"; id: string } | { kind: "rejected" } | { kind: "uncertain" };

/**
 * Sends a create request once. Only a client error proves that nothing was made: the
 * server commits before it reads the new item back, and a proxy can answer 5xx after
 * that, so everything else is uncertain.
 */
export async function createItem(
  request: (signal: AbortSignal) => Promise<Reply>,
  timeoutMs = CREATE_TIMEOUT_MS
): Promise<CreateOutcome> {
  let reply: Reply;
  try {
    reply = await abortAfter(timeoutMs, request);
  } catch {
    return { kind: "uncertain" };
  }

  // Never sent, so there is nothing to go and check.
  if (reply.refused) return { kind: "rejected" };
  if (reply.status >= 400 && reply.status < 500 && reply.status !== 408) return { kind: "rejected" };

  const id = (reply.data as { id?: unknown } | null)?.id;
  return !reply.error && typeof id === "string" && id ? { kind: "saved", id } : { kind: "uncertain" };
}

/**
 * Uploads one at a time, the chosen primary first. Photos are sent as primary until one
 * gets through. Returns the photos whose upload could not be confirmed.
 */
export async function uploadPhotos(
  upload: (photo: DraftPhoto, primary: boolean, signal: AbortSignal) => Promise<{ error: boolean }>,
  photos: DraftPhoto[],
  timeoutMs = UPLOAD_TIMEOUT_MS
): Promise<DraftPhoto[]> {
  const failed: DraftPhoto[] = [];
  let needsPrimary = true;

  for (const photo of [...photos].sort((a, b) => Number(b.primary) - Number(a.primary))) {
    try {
      const reply = await abortAfter(timeoutMs, signal => upload(photo, needsPrimary, signal));
      if (reply.error) failed.push(photo);
      else needsPrimary = false;
    } catch {
      failed.push(photo);
    }
  }

  return failed;
}

const isRecord = (value: unknown): value is Record<string, unknown> =>
  !!value && typeof value === "object" && !Array.isArray(value);
const text = (value: unknown) => (typeof value === "string" ? value : "");
const strings = (value: unknown) => (Array.isArray(value) ? value.filter(v => typeof v === "string") : []);

/** Reads a stored session, dropping whatever is not what it should be. */
export function parseSession(raw: string | null): Session {
  const session = emptySession();
  let stored: unknown;
  try {
    stored = JSON.parse(raw ?? "null");
  } catch {
    return session;
  }
  if (!isRecord(stored)) return session;

  session.active = stored.active === true;

  if (isRecord(stored.config)) {
    const config = stored.config;
    session.config = {
      baseName: text(config.baseName),
      // JSON has no NaN: a number field left empty is stored as null, and must not
      // come back as a number that might already be taken.
      nextNumber:
        typeof config.nextNumber === "number" ? config.nextNumber : config.nextNumber === null ? Number.NaN : 1,
      locationId: text(config.locationId),
      tagIds: strings(config.tagIds),
      boxCode: text(config.boxCode),
      followUpTag: config.followUpTag === true,
    };
  }

  if (isRecord(stored.pending)) {
    for (const [saveId, value] of Object.entries(stored.pending)) {
      if (!isRecord(value) || typeof value.number !== "number") continue;
      const common = { name: text(value.name), number: value.number };
      if (value.stage === "creating") session.pending[saveId] = { stage: "creating", ...common };
      if (value.stage === "uploading" && text(value.itemId)) {
        session.pending[saveId] = { stage: "uploading", ...common, itemId: text(value.itemId) };
      }
    }
  }

  if (isRecord(stored.settled)) {
    for (const [saveId, created] of Object.entries(stored.settled)) {
      if (typeof created === "boolean") session.settled[saveId] = created;
    }
  }

  if (Array.isArray(stored.reports)) {
    session.reports = stored.reports.filter(isRecord).map(report => ({
      saveId: text(report.saveId),
      itemId: text(report.itemId),
      name: text(report.name),
      failedNames: strings(report.failedNames),
    }));
  }

  return session;
}
