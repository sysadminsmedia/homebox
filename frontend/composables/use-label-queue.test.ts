import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { computed, effectScope, ref } from "vue";

import type { NewEntry } from "../lib/label-queue";
import { useLabelQueue } from "./use-label-queue";

const item = (entityId: string, copies = 1): NewEntry => ({
  templateId: "t",
  kind: "item",
  entityId,
  name: entityId,
  copies,
});

let data: Map<string, string>;
let auth: { user?: { id: string; defaultGroupId: string } };
let preferences: ReturnType<typeof ref<{ collectionId: string | null }>>;

beforeEach(() => {
  data = new Map();
  auth = { user: { id: "u", defaultGroupId: "home" } };
  preferences = ref({ collectionId: null });
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => void data.set(key, value),
  });
  vi.stubGlobal("computed", computed);
  vi.stubGlobal("ref", ref);
  vi.stubGlobal("useAuthContext", () => auth);
  vi.stubGlobal("useViewPreferences", () => preferences);
});
afterEach(() => vi.unstubAllGlobals());

const stored = (collection = "home") =>
  (JSON.parse(data.get(`homebox/label-queue/v1/u/${collection}`) ?? "[]") as NewEntry[]).map(
    e => `${e.entityId}x${e.copies}`
  );

describe("useLabelQueue", () => {
  it("still saves a confirmation after the page that started it is gone", () => {
    const scope = effectScope();
    const queue = scope.run(() => useLabelQueue())!;
    queue.add([item("a", 2)]);
    const run = queue.bind();
    const id = queue.entries.value[0]!.id;
    scope.stop();
    run.consume(id);
    expect(stored()).toEqual(["ax1"]);
  });

  it("keeps removing from the queue a run started on when the collection changes", () => {
    const queue = useLabelQueue();
    queue.add([item("a", 2)]);
    const run = queue.bind();
    const id = queue.entries.value[0]!.id;
    preferences.value = { collectionId: "other" };
    queue.add([item("b")]);
    run.consume(id);
    expect(stored()).toEqual(["ax1"]);
    expect(stored("other")).toEqual(["bx1"]);
    expect(queue.entries.value.map(e => e.entityId)).toEqual(["b"]);
  });

  it("adds to the queue of the moment it was bound, after the collection changes", () => {
    const queue = useLabelQueue();
    const into = queue.bind();
    preferences.value = { collectionId: "other" };
    expect(into.add([item("a")])).toBe(1);
    expect(stored()).toEqual(["ax1"]);
    expect(stored("other")).toEqual([]);
  });

  it("can stay on the collection it was opened in", () => {
    const queue = useLabelQueue({ pinned: true });
    queue.add([item("a")]);
    preferences.value = { collectionId: "other" };
    queue.add([item("b")]);
    expect(queue.entries.value.map(e => e.entityId)).toEqual(["a", "b"]);
    expect(stored("other")).toEqual([]);
  });

  it("applies a change to what another tab saved, not to what it last read", () => {
    const queue = useLabelQueue();
    queue.add([item("a")]);
    const id = queue.entries.value[0]!.id;
    // Another tab adds b; this one has not had the storage event yet.
    const key = "homebox/label-queue/v1/u/home";
    data.set(key, JSON.stringify([...JSON.parse(data.get(key)!), { id: "other-tab", ...item("b") }]));
    queue.bind().consume(id);
    expect(stored()).toEqual(["bx1"]);
  });

  it("reads unreadable storage as an empty queue", () => {
    data.set("homebox/label-queue/v1/u/home", "{not json");
    expect(useLabelQueue().entries.value).toEqual([]);
  });

  it("does not pretend to have saved when storage is full", () => {
    const queue = useLabelQueue();
    localStorage.setItem = () => {
      throw new Error("QuotaExceededError");
    };
    expect(() => queue.add([item("a")])).toThrow("QuotaExceededError");
  });

  it("says how many copies fitted under the cap", () => {
    const queue = useLabelQueue();
    expect(queue.add([item("a", 99)])).toBe(99);
    expect(queue.add([item("a", 10), item("b", 2)])).toBe(3);
    expect(queue.add([item("a")])).toBe(0);
  });

  it("writes nothing when signed out", () => {
    auth.user = undefined;
    const queue = useLabelQueue();
    queue.add([item("a")]);
    expect(queue.entries.value).toEqual([]);
    expect(data.size).toBe(0);
  });
});
