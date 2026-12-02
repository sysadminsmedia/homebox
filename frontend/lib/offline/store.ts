// IndexedDB persistence for offline mode. Kept dependency-free on purpose: a
// handful of object stores with promise wrappers is all we need.
//
//   responses  "<tenant>|<url>" -> last successful JSON body of a GET
//   snapshot   "<tenant>"       -> every entity summary (items + locations)
//   outbox     auto-increment   -> writes made offline, replayed in order
//   meta       key             -> id map (offline id -> server id) etc.

import type { EntitySummary } from "../api/types/data-contracts";

const DB_NAME = "homebox-offline";
const DB_VERSION = 1;

export type CachedResponse = { key: string; data: unknown; savedAt: number };

export type Snapshot = { tenant: string; summaries: EntitySummary[]; savedAt: number };

type OutboxBase = {
  seq?: number;
  tenant: string;
  headers: Record<string, string>;
  queuedAt: string;
  /** The account that queued it; only that account sees and uploads it. */
  user?: string;
  /** A send was started; if it never reported back the server may have it. */
  attempted?: boolean;
  /** Set when the server rejected it — kept so the user can see and discard it. */
  error?: string;
};

export type OutboxCreate = OutboxBase & {
  kind: "create";
  tempId: string;
  url: string;
  body: Record<string, unknown>;
};

export type OutboxAttachment = OutboxBase & {
  kind: "attachment";
  entityId: string;
  file: Blob;
  fileName: string;
  name: string;
  type: string | null;
  primary: string | null;
};

export type OutboxMove = OutboxBase & {
  kind: "move";
  entityId: string;
  parentId: string;
  url: string;
  body: Record<string, unknown>;
  /** For the pending list: "Lichterkette → Kiste 3". */
  entityName: string;
  targetName: string;
};

/** A small edit made offline: quantity and/or tags (PATCH). Last write wins. */
export type OutboxPatch = OutboxBase & {
  kind: "patch";
  entityId: string;
  url: string;
  body: { id: string; quantity?: number; tagIds?: string[] };
  entityName: string;
};

/** Set one custom text field, e.g. "Zuletzt geprüft" after a box check. */
export type OutboxField = OutboxBase & {
  kind: "field";
  entityId: string;
  name: string;
  value: string;
  entityName: string;
};

/** A tag created offline; its temporary id is mapped like a new entity's. */
export type OutboxTag = OutboxBase & {
  kind: "tag";
  tempId: string;
  url: string;
  body: { name: string; description?: string; color?: string; icon?: string; parentId?: string | null };
};

export type OutboxEntry = OutboxCreate | OutboxAttachment | OutboxMove | OutboxPatch | OutboxField | OutboxTag;

let dbPromise: Promise<IDBDatabase> | null = null;

export function offlineStorageAvailable(): boolean {
  return typeof indexedDB !== "undefined";
}

function open(): Promise<IDBDatabase> {
  if (!dbPromise) {
    dbPromise = new Promise((resolve, reject) => {
      const req = indexedDB.open(DB_NAME, DB_VERSION);
      req.onupgradeneeded = () => {
        const db = req.result;
        db.createObjectStore("responses", { keyPath: "key" });
        db.createObjectStore("snapshot", { keyPath: "tenant" });
        db.createObjectStore("outbox", { keyPath: "seq", autoIncrement: true });
        db.createObjectStore("meta");
      };
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => {
        dbPromise = null;
        reject(req.error);
      };
    });
  }
  return dbPromise;
}

function wrap<T>(req: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
}

async function tx<T>(store: string, mode: IDBTransactionMode, fn: (s: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  const db = await open();
  return wrap(fn(db.transaction(store, mode).objectStore(store)));
}

const ENTITY_ID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export const responseKey = (tenant: string, url: string) => `${tenant}|${url}`;

export async function getResponse<T = unknown>(tenant: string, url: string): Promise<T | undefined> {
  const row = await tx<CachedResponse | undefined>("responses", "readonly", s => s.get(responseKey(tenant, url)));
  return row?.data as T | undefined;
}

export function putResponse(tenant: string, url: string, data: unknown): Promise<IDBValidKey> {
  return tx("responses", "readwrite", s => s.put({ key: responseKey(tenant, url), data, savedAt: Date.now() }));
}

/** All cached entity details of a tenant in one read (offline search). */
export async function getEntityDetails<T = unknown>(tenant: string): Promise<Map<string, T>> {
  const prefix = responseKey(tenant, "/api/v1/entities/");
  const rows = await tx<CachedResponse[]>("responses", "readonly", s =>
    s.getAll(IDBKeyRange.bound(prefix, prefix + "\uffff"))
  );
  const out = new Map<string, T>();
  for (const row of rows) {
    const id = String(row.key).slice(prefix.length);
    if (ENTITY_ID_RE.test(id)) out.set(id, row.data as T);
  }
  return out;
}

/** Drops cached detail responses for entities that no longer exist. */
export async function pruneEntityResponses(tenant: string, keepIds: Set<string>): Promise<void> {
  const prefix = responseKey(tenant, "/api/v1/entities/");
  const keys = (await tx<IDBValidKey[]>("responses", "readonly", s => s.getAllKeys())) as string[];
  const stale = keys.filter(k => {
    if (!k.startsWith(prefix)) return false;
    const id = k.slice(prefix.length).split(/[/?]/)[0] ?? "";
    // Only real entity ids; /entities/tree and friends are endpoints.
    return ENTITY_ID_RE.test(id) && !keepIds.has(id);
  });
  for (const k of stale) {
    await tx("responses", "readwrite", s => s.delete(k));
  }
}

export function getSnapshot(tenant: string): Promise<Snapshot | undefined> {
  return tx<Snapshot | undefined>("snapshot", "readonly", s => s.get(tenant));
}

export function putSnapshot(snapshot: Snapshot): Promise<IDBValidKey> {
  return tx("snapshot", "readwrite", s => s.put(snapshot));
}

// Fork: queued writes belong to the account that made them. Someone else
// signing in on the same device neither sees nor uploads them; they wait until
// their owner is back. Entries from before this existed have no owner and
// count for whoever is signed in.
let outboxUser: string | null = null;

export async function loadOutboxUser(): Promise<void> {
  const stored = (await getMeta<string>("user")) ?? null;
  // The server may have named the signed-in account during the read: that wins.
  outboxUser ??= stored;
}

/** Called whenever the server says who is signed in (GET /users/self). */
export async function setOutboxUser(id: string): Promise<void> {
  if (!id || id === outboxUser) return;
  outboxUser = id;
  await setMeta("user", id);
}

export async function listOutbox(): Promise<OutboxEntry[]> {
  const all = await tx<OutboxEntry[]>("outbox", "readonly", s => s.getAll());
  return all.filter(e => !e.user || !outboxUser || e.user === outboxUser);
}

/** Every queued write on this device, whoever made it. */
export function countOutbox(): Promise<number> {
  return tx<number>("outbox", "readonly", s => s.count());
}

export async function addOutbox(entry: OutboxEntry): Promise<number> {
  if (outboxUser) entry.user = outboxUser;
  return (await tx("outbox", "readwrite", s => s.add(entry))) as number;
}

export function putOutbox(entry: OutboxEntry): Promise<IDBValidKey> {
  return tx("outbox", "readwrite", s => s.put(entry));
}

export function deleteOutbox(seq: number): Promise<undefined> {
  return tx("outbox", "readwrite", s => s.delete(seq));
}

export async function getMeta<T>(key: string): Promise<T | undefined> {
  return (await tx("meta", "readonly", s => s.get(key))) as T | undefined;
}

export function setMeta(key: string, value: unknown): Promise<IDBValidKey> {
  return tx("meta", "readwrite", s => s.put(value, key));
}

/** Offline id -> server id, for entities created offline and synced since. */
export async function getIdMap(): Promise<Record<string, string>> {
  return (await getMeta<Record<string, string>>("idmap")) ?? {};
}

export async function mapId(tempId: string, realId: string): Promise<void> {
  const map = await getIdMap();
  map[tempId] = realId;
  await setMeta("idmap", map);
}

/** Forget cached inventory data (on logout). Unsynced writes are kept. */
export async function clearCachedData(): Promise<void> {
  await tx("responses", "readwrite", s => s.clear());
  await tx("snapshot", "readwrite", s => s.clear());
}
