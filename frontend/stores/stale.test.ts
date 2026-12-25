import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { useEntityTypeStore } from "./entityTypes";
import { useLocationStore } from "./locations";
import { useTagStore } from "./tags";

type Result = { data: unknown; error: boolean };

const pending: ((result: Result) => void)[] = [];
const request = () => new Promise<Result>(resolve => pending.push(resolve));

vi.stubGlobal("useUserApi", () => ({
  tags: { getAll: request },
  items: { getLocations: request, getTree: request },
  entityTypes: { getAll: request },
}));

const resources = [
  ["tags", () => useTagStore(), "refresh", "allTags"],
  ["parent locations", () => useLocationStore(), "refreshParents", "parents"],
  ["all locations", () => useLocationStore(), "refreshChildren", "Locations"],
  ["location tree", () => useLocationStore(), "refreshTree", "tree"],
  ["entity types", () => useEntityTypeStore(), "refresh", "types"],
] as const;

describe.each(resources)("reloading %s", (_, useStore, action, field) => {
  beforeEach(() => {
    setActivePinia(createPinia());
    pending.length = 0;
  });

  function start() {
    const store = useStore() as unknown as Record<string, unknown> & Record<typeof action, () => Promise<Result>>;
    const older = store[action]();
    const newer = store[action]();
    return { store, older, newer };
  }

  test("a slow older response does not undo a newer one", async () => {
    const { store, older, newer } = start();

    pending[1]!({ data: ["new"], error: false });
    await newer;
    pending[0]!({ data: ["old"], error: false });
    await older;

    expect(store[field]).toEqual(["new"]);
  });

  test("responses in order are both applied", async () => {
    const { store, older, newer } = start();

    pending[0]!({ data: ["old"], error: false });
    await older;
    expect(store[field]).toEqual(["old"]);

    pending[1]!({ data: ["new"], error: false });
    await newer;
    expect(store[field]).toEqual(["new"]);
  });

  test("an older response still lands if the newer request failed", async () => {
    const { store, older, newer } = start();

    pending[1]!({ data: null, error: true });
    await newer.catch(() => {});
    pending[0]!({ data: ["old"], error: false });
    await older;

    expect(store[field]).toEqual(["old"]);
  });
});

describe("the first load of entity types", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    pending.length = 0;
  });

  test("is shared by callers that only need the types to be there", async () => {
    const store = useEntityTypeStore();
    const both = [store.ensureFetched(), store.ensureFetched()];
    expect(pending).toHaveLength(1);

    pending[0]!({ data: ["type"], error: false });
    await Promise.all(both);
  });

  test("can be retried after it fails", async () => {
    const store = useEntityTypeStore();
    const first = store.ensureFetched();
    pending[0]!({ data: null, error: true });
    await expect(first).rejects.toBeTruthy();

    const second = store.ensureFetched();
    expect(pending).toHaveLength(2);
    pending[1]!({ data: ["type"], error: false });
    await second;
    expect(store.types).toEqual(["type"]);
  });
});
