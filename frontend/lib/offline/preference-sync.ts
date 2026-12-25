/**
 * Preference changes the server has not taken yet. Kept across reloads, so that
 * something changed offline is not undone by the server's older copy, and kept
 * field by field, so that it does not undo what changed elsewhere beside it.
 */
const KEY = "homebox/preferences/unsynced";

type Store = Pick<Storage, "getItem" | "setItem" | "removeItem">;

// An interface breaks the self-reference that a type alias cannot express.
interface PreferenceChangeTree {
  [key: string]: PreferenceChange;
}
/** `true` for a value changed as a whole, otherwise which parts of it changed. */
export type PreferenceChange = true | PreferenceChangeTree;
export type PreferenceChanges = PreferenceChangeTree;

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isPrototypeKey(key: string): boolean {
  return key === "__proto__" || key === "constructor" || key === "prototype";
}

/** What differs between two values, or null when nothing does. */
export function getPreferenceChange(previousValue: unknown, nextValue: unknown): PreferenceChange | null {
  if (JSON.stringify(previousValue) === JSON.stringify(nextValue)) {
    return null;
  }

  if (!isPlainObject(previousValue) || !isPlainObject(nextValue)) {
    return true;
  }

  const changedFields: PreferenceChangeTree = {};
  const keys = new Set([...Object.keys(previousValue), ...Object.keys(nextValue)]);

  for (const key of keys) {
    if (isPrototypeKey(key)) {
      continue;
    }

    const nestedChange = getPreferenceChange(previousValue[key], nextValue[key]);
    if (nestedChange !== null) {
      changedFields[key] = nestedChange;
    }
  }

  // The same fields in another order are not a change.
  return Object.keys(changedFields).length > 0 ? changedFields : null;
}

/** The server's value with the local changes laid over it. */
export function mergeSyncedValue(serverValue: unknown, localValue: unknown, localChange?: PreferenceChange): unknown {
  if (localChange === undefined) {
    return serverValue;
  }

  if (localChange === true || !isPlainObject(serverValue) || !isPlainObject(localValue)) {
    return localValue;
  }

  const mergedValue: Record<string, unknown> = {};
  const keys = new Set([...Object.keys(serverValue), ...Object.keys(localValue)]);

  for (const key of keys) {
    if (isPrototypeKey(key)) {
      continue;
    }

    const nestedChange = localChange[key];
    if (nestedChange !== undefined) {
      mergedValue[key] = mergeSyncedValue(serverValue[key], localValue[key], nestedChange);
      continue;
    }

    mergedValue[key] = Object.hasOwn(serverValue, key) ? serverValue[key] : localValue[key];
  }

  return mergedValue;
}

/** Everything either set of changes touched. */
export function mergeChanges(first: PreferenceChanges, second: PreferenceChanges): PreferenceChanges {
  const merged: PreferenceChanges = { ...first };

  for (const [key, change] of Object.entries(second)) {
    if (isPrototypeKey(key)) {
      continue;
    }

    const existing = Object.hasOwn(merged, key) ? merged[key]! : undefined;
    if (existing === undefined) {
      merged[key] = change;
    } else {
      merged[key] = existing === true || change === true ? true : mergeChanges(existing, change);
    }
  }

  return merged;
}

function toChanges(value: unknown): PreferenceChanges {
  const changes: PreferenceChanges = {};
  if (!isPlainObject(value)) {
    return changes;
  }

  for (const [key, change] of Object.entries(value)) {
    if (isPrototypeKey(key)) {
      continue;
    }

    if (change === true) {
      changes[key] = true;
    } else if (isPlainObject(change)) {
      changes[key] = toChanges(change);
    }
  }

  return changes;
}

function store(): Store | undefined {
  try {
    return globalThis.localStorage;
  } catch {
    return undefined;
  }
}

export function loadUnsynced(storage = store()): PreferenceChanges {
  try {
    const parsed: unknown = JSON.parse(storage?.getItem(KEY) ?? "{}");
    // A bare list of names says nothing about which parts changed.
    if (Array.isArray(parsed)) {
      return toChanges(Object.fromEntries(parsed.filter(k => typeof k === "string").map(k => [k, true])));
    }
    return toChanges(parsed);
  } catch {
    return {};
  }
}

export function hasUnsynced(storage = store()): boolean {
  return Object.keys(loadUnsynced(storage)).length > 0;
}

export function addUnsynced(changes: PreferenceChanges, storage = store()) {
  if (Object.keys(changes).length === 0) return;
  try {
    storage?.setItem(KEY, JSON.stringify(mergeChanges(loadUnsynced(storage), changes)));
  } catch {
    // Without storage the change simply is not remembered across reloads.
  }
}

export function clearUnsynced(storage = store()) {
  try {
    storage?.removeItem(KEY);
  } catch {
    // Nothing to do.
  }
}
