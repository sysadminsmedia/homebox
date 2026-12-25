import { describe, expect, test } from "vitest";
import {
  addUnsynced,
  clearUnsynced,
  getPreferenceChange,
  hasUnsynced,
  loadUnsynced,
  mergeChanges,
  mergeSyncedValue,
} from "./preference-sync";

function storage() {
  const items = new Map<string, string>();
  return {
    getItem: (key: string) => items.get(key) ?? null,
    setItem: (key: string, value: string) => void items.set(key, value),
    removeItem: (key: string) => void items.delete(key),
  };
}

const settings = (duplicate: Record<string, boolean>) => ({
  copyMaintenance: false,
  copyAttachments: true,
  ...duplicate,
});

describe("unsynced preference changes", () => {
  test("accumulate until saved", () => {
    const store = storage();
    addUnsynced({ theme: true }, store);
    addUnsynced({ duplicateSettings: { copyMaintenance: true } }, store);
    addUnsynced({ duplicateSettings: { copyAttachments: true }, theme: true }, store);
    expect(loadUnsynced(store)).toEqual({
      theme: true,
      duplicateSettings: { copyMaintenance: true, copyAttachments: true },
    });
    clearUnsynced(store);
    expect(hasUnsynced(store)).toBe(false);
  });

  test("keep a value changed as a whole that way", () => {
    expect(mergeChanges({ a: true }, { a: { b: true } })).toEqual({ a: true });
    expect(mergeChanges({ a: { b: true } }, { a: true })).toEqual({ a: true });
  });

  test("leave a sibling changed elsewhere alone after a reload", () => {
    const store = storage();
    const before = settings({});
    const local = settings({ copyMaintenance: true });
    addUnsynced({ duplicateSettings: getPreferenceChange(before, local)! }, store);

    // Another device changed the sibling before this one got back.
    const server = settings({ copyAttachments: false });
    const merged = mergeSyncedValue(server, local, loadUnsynced(store).duplicateSettings);
    expect(merged).toEqual({ copyMaintenance: true, copyAttachments: false });
  });

  test("read a stored list of names as whole values", () => {
    const store = storage();
    store.setItem("homebox/preferences/unsynced", JSON.stringify(["theme", "duplicateSettings", 4]));
    expect(loadUnsynced(store)).toEqual({ theme: true, duplicateSettings: true });
  });

  test("see no change in reordered fields", () => {
    expect(getPreferenceChange({ a: 1, b: 2 }, { b: 2, a: 1 })).toBeNull();
  });

  test("tolerate broken or missing storage", () => {
    const store = storage();
    store.setItem("homebox/preferences/unsynced", "{not json");
    expect(loadUnsynced(store)).toEqual({});
    expect(() => addUnsynced({ theme: true }, undefined)).not.toThrow();
  });
});
