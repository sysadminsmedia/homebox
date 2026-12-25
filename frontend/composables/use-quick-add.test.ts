import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ref } from "vue";

import { useQuickAdd } from "./use-quick-add";

const ok = <T>(data: T, status = 200) => ({ status, error: false, data });
const fail = (status = 500) => ({ status, error: true, data: {} });

let data: Map<string, string>;
let auth: { user?: { id: string; defaultGroupId: string } };
let preferences: ReturnType<typeof ref<{ collectionId: string | null }>>;
let api: ReturnType<typeof fakeApi>;
/** Holds back the decoding of photos until released. */
let decoding: Promise<void> | undefined;
let run = 0;

function fakeApi() {
  let created = 0;
  return {
    entityTypes: { getAll: vi.fn(async () => ok([{ id: "location", isLocation: true }, { id: "item" }])) },
    tags: {
      getAll: vi.fn(async () => ok([{ id: "shared", name: "Shared" }])),
      create: vi.fn(async () => ok({ id: "follow" }, 201)),
    },
    items: {
      create: vi.fn<(...args: unknown[]) => Promise<ReturnType<typeof ok>>>(async () =>
        ok({ id: `item-${++created}` }, 201)
      ),
      getLocation: vi.fn(async () => ok({ id: "loc" })),
      attachments: { add: vi.fn<(...args: unknown[]) => Promise<ReturnType<typeof ok>>>(async () => ok({}, 201)) },
    },
  };
}

/** Fails for a file called "bad". */
class FakeReader {
  onload?: (event: unknown) => void;
  onerror?: () => void;
  readAsDataURL(file: File) {
    void Promise.resolve(decoding).then(() =>
      file.name === "bad" ? this.onerror?.() : this.onload?.({ target: { result: `data:${file.name}` } })
    );
  }
}

beforeEach(() => {
  data = new Map();
  // Its own user, so that no state is left over from the test before.
  auth = { user: { id: `u${++run}`, defaultGroupId: "home" } };
  preferences = ref({ collectionId: null });
  api = fakeApi();
  decoding = undefined;
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => void data.set(key, value),
    removeItem: (key: string) => void data.delete(key),
  });
  vi.stubGlobal("FileReader", FakeReader);
  vi.stubGlobal("useAuthContext", () => auth);
  vi.stubGlobal("useViewPreferences", () => preferences);
  vi.stubGlobal("useUserApi", () => api);
});
afterEach(() => vi.unstubAllGlobals());

const file = (name: string) => new File(["x"], name, { type: "image/jpeg" });
const stored = (collection = "home") => JSON.parse(data.get(`homebox/quick-add/v1/u${run}/${collection}`)!);

async function session(patch = {}) {
  const quickAdd = useQuickAdd();
  await quickAdd.configure({ baseName: "Holiday Box", locationId: "loc", ...patch });
  await quickAdd.addFiles([file("a")]);
  return quickAdd;
}

const sentName = (call: number) => (api.items.create.mock.calls[call]![0] as { name: string }).name;

describe("useQuickAdd", () => {
  it("counts up after each save, clears the photos and keeps the defaults", async () => {
    const quickAdd = await session({ tagIds: ["shared", "deleted"], boxCode: "A1" });
    expect((await quickAdd.save()).kind).toBe("saved");
    expect(quickAdd.state.photos).toEqual([]);
    expect(quickAdd.nextName.value).toBe("Holiday Box 2");

    await quickAdd.addFiles([file("b")]);
    await quickAdd.save();
    expect([sentName(0), sentName(1)]).toEqual(["Holiday Box 1", "Holiday Box 2"]);
    expect(api.items.create.mock.calls[1]![0]).toMatchObject({ tagIds: ["shared"], parentId: "loc" });
    expect(stored().config).toMatchObject({ nextNumber: 3, locationId: "loc", boxCode: "A1" });
    expect(stored().pending).toEqual({});
  });

  it("keeps a cleared number invalid through later changes", async () => {
    const quickAdd = await session();
    quickAdd.configure({ nextNumber: Number.NaN });
    quickAdd.configure({ boxCode: "B2" });
    expect(quickAdd.problem.value).toBe("number");
    expect((await quickAdd.save()).kind).toBe("invalid");
  });

  it("needs a photo", async () => {
    const quickAdd = useQuickAdd();
    quickAdd.configure({ baseName: "Box", locationId: "loc" });
    expect((await quickAdd.save()).kind).toBe("ignored");
    expect(api.items.create).not.toHaveBeenCalled();
  });

  it.each([
    ["creates", []],
    ["reuses", [{ id: "follow", name: "quick add" }]],
  ])("%s the follow-up tag, once", async (verb, tags) => {
    api.tags.getAll.mockResolvedValue(ok([{ id: "shared", name: "Shared" }, ...tags]));
    const quickAdd = await session({ tagIds: ["follow"].filter(() => tags.length > 0), followUpTag: true });
    await quickAdd.save();
    expect(api.tags.create).toHaveBeenCalledTimes(verb === "creates" ? 1 : 0);
    expect(api.items.create.mock.calls[0]![0]).toMatchObject({ tagIds: ["follow"] });
  });

  it.each(["tags", "entityTypes"] as const)("creates nothing when %s cannot be loaded", async what => {
    api[what].getAll.mockResolvedValue(fail() as never);
    const quickAdd = await session({ tagIds: ["shared"] });
    expect((await quickAdd.save()).kind).toBe("unavailable");
    expect(api.items.create).not.toHaveBeenCalled();
    expect(quickAdd.state.photos).toHaveLength(1);
    expect(quickAdd.locked.value).toBe(false);
  });

  it("keeps the photos and the number when the server refuses", async () => {
    api.items.create.mockResolvedValue(fail(400) as never);
    const quickAdd = await session();
    expect((await quickAdd.save()).kind).toBe("rejected");
    expect(quickAdd.state.photos).toHaveLength(1);
    expect(quickAdd.nextName.value).toBe("Holiday Box 1");
    expect(quickAdd.unresolved.value).toEqual([]);
  });

  describe("after an unconfirmed create", () => {
    async function uncertain() {
      api.items.create.mockRejectedValueOnce(new TypeError("Failed to fetch"));
      const quickAdd = await session();
      expect((await quickAdd.save()).kind).toBe("uncertain");
      return quickAdd;
    }

    it("blocks saving and new photos until the user has checked", async () => {
      const quickAdd = await uncertain();
      expect(quickAdd.unresolved.value).toMatchObject([{ name: "Holiday Box 1" }]);
      expect((await quickAdd.save()).kind).toBe("ignored");
      expect((await quickAdd.addFiles([file("b")])).refused).toBe("unresolved");
      expect(api.items.create).toHaveBeenCalledTimes(1);
      expect(quickAdd.state.photos).toHaveLength(1);
    });

    it("moves on when the item exists, keeping the photos that were never sent", async () => {
      const quickAdd = await uncertain();
      const { saveId } = quickAdd.unresolved.value[0]!;
      await quickAdd.resolve(saveId, true);
      expect(quickAdd.state.photos).toEqual([]);
      expect(quickAdd.nextName.value).toBe("Holiday Box 2");
      expect(quickAdd.reports.value).toMatchObject([{ itemId: "", name: "Holiday Box 1", failedNames: ["a"] }]);
      expect(quickAdd.state.failedPhotos[saveId]!.map(p => p.photoName)).toEqual(["a"]);
    });

    it("keeps the photos and number when it does not", async () => {
      const quickAdd = await uncertain();
      await quickAdd.resolve(quickAdd.unresolved.value[0]!.saveId, false);
      expect(quickAdd.state.photos).toHaveLength(1);
      expect((await quickAdd.save()).kind).toBe("saved");
      expect(sentName(1)).toBe("Holiday Box 1");
    });
  });

  it("asks to check a create that was under way when the page was lost", () => {
    data.set(
      `homebox/quick-add/v1/u${run}/home`,
      JSON.stringify({
        pending: {
          a: { stage: "creating", name: "Box 4", number: 4 },
          b: { stage: "uploading", name: "Box 3", number: 3, itemId: "three" },
        },
      })
    );
    const quickAdd = useQuickAdd();
    expect(quickAdd.unresolved.value).toMatchObject([{ name: "Box 4" }]);
    expect(quickAdd.interrupted.value).toMatchObject([{ itemId: "three" }]);
  });

  it("keeps each failure report, and its photos, until dismissed", async () => {
    api.items.attachments.add.mockResolvedValueOnce(fail() as never);
    const quickAdd = await session();
    expect(await quickAdd.save()).toMatchObject({ kind: "saved", itemId: "item-1", failed: 1 });
    expect(quickAdd.nextName.value).toBe("Holiday Box 2");

    await quickAdd.addFiles([file("b")]);
    await quickAdd.save();
    const [report] = quickAdd.reports.value;
    expect(report).toMatchObject({ itemId: "item-1", failedNames: ["a"] });
    expect(quickAdd.state.failedPhotos[report!.saveId]).toHaveLength(1);

    quickAdd.dismiss(report!.saveId);
    expect(quickAdd.reports.value).toEqual([]);
    expect(quickAdd.state.failedPhotos).toEqual({});
  });

  it("finishes in the collection it was opened in", async () => {
    api.items.create.mockImplementationOnce(async () => {
      preferences.value = { collectionId: "other" };
      auth.user = undefined;
      return ok({ id: "item-1" }, 201);
    });
    const quickAdd = await session();
    expect((await quickAdd.save()).kind).toBe("saved");
    expect(stored().config.nextNumber).toBe(2);
    expect(data.has(`homebox/quick-add/v1/u${run}/other`)).toBe(false);
  });

  it("still uploads and counts when storage refuses writes", async () => {
    vi.stubGlobal("localStorage", {
      getItem: () => null,
      setItem: () => {
        throw new Error("quota");
      },
    });
    const quickAdd = await session();
    expect((await quickAdd.save()).kind).toBe("saved");
    expect(api.items.attachments.add).toHaveBeenCalledTimes(1);
    expect(quickAdd.nextName.value).toBe("Holiday Box 2");
  });

  it("will not save while a photo is still being decoded, so it stays with its item", async () => {
    const quickAdd = await session();
    let release!: () => void;
    decoding = new Promise(resolve => (release = resolve));
    const adding = quickAdd.addFiles([file("slow")]);

    expect((await quickAdd.save()).kind).toBe("ignored");
    expect(api.items.create).not.toHaveBeenCalled();

    release();
    await adding;
    await quickAdd.save();
    expect(api.items.attachments.add.mock.calls.map(c => c[2])).toEqual(["a", "slow"]);
    expect(quickAdd.state.photos).toEqual([]);
  });

  it("releases the pending count and keeps the good photos when one cannot be read", async () => {
    const quickAdd = await session();
    expect(await quickAdd.addFiles([file("bad"), file("b")])).toMatchObject({ unreadable: 1, dropped: 0 });
    expect(await quickAdd.addFiles(Promise.reject(new Error("no frame")))).toMatchObject({ unreadable: 1 });
    expect(quickAdd.state.pendingSources).toBe(0);
    expect(quickAdd.state.photos.map(p => p.photoName)).toEqual(["a", "b"]);
  });

  it("holds at most five photos with one primary, however they arrive", async () => {
    const quickAdd = useQuickAdd();
    const [first, second] = await Promise.all([
      quickAdd.addFiles([file("a"), file("b"), file("c")]),
      quickAdd.addFiles([file("d"), file("e"), file("f")]),
    ]);
    expect(first.dropped + second.dropped).toBe(1);
    expect(quickAdd.state.photos).toHaveLength(5);
    expect(quickAdd.state.photos.filter(p => p.primary)).toHaveLength(1);
  });

  it("refuses photos and setting changes during a save", async () => {
    let finish!: () => void;
    api.items.create.mockImplementationOnce(
      () => new Promise(resolve => (finish = () => resolve(ok({ id: "item-1" }, 201))))
    );
    const quickAdd = await session();
    const saving = quickAdd.save();
    expect((await quickAdd.addFiles([file("b")])).refused).toBe("saving");
    quickAdd.configure({ nextNumber: 40 });
    expect((await quickAdd.save()).kind).toBe("ignored");
    await vi.waitFor(() => expect(finish).toBeDefined());
    finish();
    await saving;
    expect(quickAdd.nextName.value).toBe("Holiday Box 2");
  });

  describe.each([
    ["with Web Locks", true],
    ["without them", false],
  ])("in two tabs %s", (_, locks) => {
    /** A second copy of the module is a second tab: its own state, the same storage. */
    async function tabs() {
      if (!locks) vi.stubGlobal("navigator", {});
      // A browser tells a tab about what the others stored.
      const listeners: ((event: { key: string }) => void)[] = [];
      vi.stubGlobal("addEventListener", (type: string, listener: (event: { key: string }) => void) => {
        if (type === "storage") listeners.push(listener);
      });
      vi.stubGlobal("localStorage", {
        getItem: (key: string) => data.get(key) ?? null,
        setItem: (key: string, value: string) => {
          data.set(key, value);
          listeners.forEach(listener => listener({ key }));
        },
        removeItem: (key: string) => void data.delete(key),
      });
      vi.resetModules();
      const first = (await import("./use-quick-add")).useQuickAdd();
      await first.configure({ baseName: "Holiday Box", locationId: "loc" });
      await first.addFiles([file("a")]);
      vi.resetModules();
      const other = (await import("./use-quick-add")).useQuickAdd();
      await other.addFiles([file("b")]);
      return [first, other] as const;
    }

    it("never creates the same number twice, also when both are still looking things up", async () => {
      let release!: () => void;
      const lookup = new Promise<void>(resolve => (release = resolve));
      api.entityTypes.getAll.mockImplementation(async () => {
        await lookup;
        return ok([{ id: "location", isLocation: true }, { id: "item" }]);
      });
      let finish!: () => void;
      const created = new Promise<void>(resolve => (finish = resolve));
      api.items.create.mockImplementationOnce(async () => {
        await created;
        return ok({ id: "item-1" }, 201);
      });

      const [first, other] = await tabs();
      const saves = [first.save(), other.save()];
      release();
      await vi.waitFor(() => expect(api.items.create).toHaveBeenCalled());
      // The second is turned away while the first is still creating.
      expect((await saves[1])!.kind).toBe("busy");
      // Nor may it decide that the first one's item does not exist.
      expect(await other.resolve(other.unresolved.value[0]!.saveId, false)).toBe(false);
      expect(stored().pending).not.toEqual({});
      finish();
      expect((await saves[0])!.kind).toBe("saved");
      expect(other.state.photos).toHaveLength(1);

      expect((await other.save()).kind).toBe("saved");
      expect([sentName(0), sentName(1)]).toEqual(["Holiday Box 1", "Holiday Box 2"]);
    });

    it("creates the follow-up tag once when both look for it before it exists", async () => {
      const [first, other] = await tabs();
      await first.configure({ followUpTag: true });
      // A server without the tag until somebody creates it, and nothing to stop a second one
      const stored: { id: string; name: string }[] = [];
      api.tags.getAll.mockImplementation(async () => {
        const seen = [...stored];
        await new Promise(resolve => setTimeout(resolve, 5));
        return ok(seen);
      });
      api.tags.create.mockImplementation(async () => {
        const tag = { id: `follow-${stored.length + 1}`, name: "Quick Add" };
        stored.push(tag);
        return ok(tag, 201);
      });

      const outcomes = await Promise.all([first.save(), other.save()]);
      // Whichever was turned away at the item itself tries again.
      if (outcomes[0]!.kind === "busy") await first.save();
      if (outcomes[1]!.kind === "busy") await other.save();

      expect(api.tags.create).toHaveBeenCalledTimes(1);
      expect(api.items.create.mock.calls.map(c => (c[0] as { tagIds: string[] }).tagIds)).toEqual([
        ["follow-1"],
        ["follow-1"],
      ]);
    });

    it.each([true, false])("applies the other tab's answer (exists: %s) to the photos", async exists => {
      api.items.create.mockRejectedValueOnce(new TypeError("Failed to fetch"));
      const [first, other] = await tabs();
      expect((await first.save()).kind).toBe("uncertain");

      expect(await other.resolve(other.unresolved.value[0]!.saveId, exists)).toBe(true);
      expect(first.unresolved.value).toEqual([]);

      if (exists) {
        expect(first.state.photos).toEqual([]);
        expect(first.reports.value).toMatchObject([{ itemId: "", name: "Holiday Box 1", failedNames: ["a"] }]);
        expect(Object.values(first.state.failedPhotos).flat()).toHaveLength(1);
        await first.addFiles([file("c")]);
      } else {
        expect(first.state.photos).toHaveLength(1);
        expect(first.reports.value).toEqual([]);
      }
      await first.save();
      expect(sentName(1)).toBe(exists ? "Holiday Box 2" : "Holiday Box 1");
      expect(api.items.attachments.add.mock.calls.map(c => c[2])).toEqual([exists ? "c" : "a"]);
    });

    it.each(["a failed upload", "an item confirmed after all"])(
      "keeps the photos of %s although the other tab dismissed the report",
      async which => {
        const unconfirmed = which !== "a failed upload";
        if (unconfirmed) api.items.create.mockRejectedValueOnce(new TypeError("Failed to fetch"));
        else api.items.attachments.add.mockResolvedValueOnce(fail() as never);
        const [first, other] = await tabs();
        await first.save();
        if (unconfirmed) await other.resolve(other.unresolved.value[0]!.saveId, true);

        await vi.waitFor(() => expect(other.reports.value).toHaveLength(1));
        const { saveId } = other.reports.value[0]!;
        await other.dismiss(saveId);
        expect(other.reports.value).toEqual([]);
        expect(first.reports.value).toMatchObject([{ saveId, failedNames: ["a"] }]);
        expect(first.state.failedPhotos[saveId]).toHaveLength(1);

        first.dismiss(saveId);
        expect(first.reports.value).toEqual([]);
        expect(first.state.failedPhotos).toEqual({});
      }
    );

    it("takes the number as it is when the item is created", async () => {
      const [first, other] = await tabs();
      let release!: () => void;
      const lookup = new Promise<void>(resolve => (release = resolve));
      api.entityTypes.getAll.mockImplementationOnce(async () => {
        await lookup;
        return ok([{ id: "location", isLocation: true }, { id: "item" }]);
      });

      const slow = other.save();
      await first.save();
      release();
      await slow;
      expect([sentName(0), sentName(1)]).toEqual(["Holiday Box 1", "Holiday Box 2"]);
    });

    it("keeps another tab's creating marker when an upload finishes meanwhile", async () => {
      let finishUpload!: () => void;
      const uploaded = new Promise<void>(resolve => (finishUpload = resolve));
      api.items.attachments.add.mockImplementationOnce(async () => {
        await uploaded;
        return ok({}, 201) as never;
      });
      const [first] = await tabs();
      const saving = first.save();
      await vi.waitFor(() => expect(api.items.attachments.add).toHaveBeenCalled());
      // The same copy of the module as the tabs, so that it shares their locks
      const { exclusively } = await import("../lib/quick-add/lock");
      const key = `homebox/quick-add/v1/u${run}/home`;
      const marker = { stage: "creating", name: "Holiday Box 2", number: 2 };

      // A third tab is between reading the session and writing its claim back.
      await exclusively(`${key}/write`, async granted => {
        expect(granted).toBe(true);
        const read = stored();
        finishUpload();
        await new Promise(resolve => setTimeout(resolve, 250));
        read.pending.third = marker;
        localStorage.setItem(key, JSON.stringify(read));
      });
      await saving;

      expect(stored().pending).toEqual({ third: marker });
      expect(first.unresolved.value).toMatchObject([{ saveId: "third" }]);
    });

    it("keeps both changes when two tabs write at once", async () => {
      const [first, other] = await tabs();
      await Promise.all([first.configure({ boxCode: "A1" }), other.configure({ baseName: "Attic" })]);
      expect(stored().config).toMatchObject({ boxCode: "A1", baseName: "Attic" });
      expect(first.config.value).toMatchObject({ boxCode: "A1", baseName: "Attic" });
      expect(other.config.value).toMatchObject({ boxCode: "A1", baseName: "Attic" });
    });
  });

  it("does not let a slow 404 clear a location picked meanwhile", async () => {
    const quickAdd = await session();
    quickAdd.state.photos = [];
    api.items.getLocation.mockImplementationOnce(async () => {
      quickAdd.configure({ locationId: "replacement" });
      return fail(404) as never;
    });
    await quickAdd.loadLocation();
    expect(quickAdd.config.value.locationId).toBe("replacement");
  });

  it("forgets a location only when the server says it is gone", async () => {
    const quickAdd = await session();
    api.items.getLocation.mockResolvedValueOnce(fail(500) as never);
    await quickAdd.loadLocation();
    expect(quickAdd.config.value.locationId).toBe("loc");
    api.items.getLocation.mockResolvedValueOnce(fail(404) as never);
    quickAdd.state.photos = [];
    await quickAdd.loadLocation();
    expect(quickAdd.config.value.locationId).toBe("");
  });
});
