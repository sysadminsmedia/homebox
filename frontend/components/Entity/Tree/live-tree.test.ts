import { describe, expect, test, vi } from "vitest";
import { createLiveTree } from "./live-tree";
import type { TreeItem } from "~~/lib/api/types/data-contracts";

const loc = (id: string, children: TreeItem[] = []): TreeItem => ({
  id,
  name: id,
  assetId: "",
  type: "location",
  typeId: "location",
  children,
});

function deferred<T>() {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>(r => (resolve = r));
  return { promise, resolve };
}

function setup(load: () => Promise<TreeItem[] | null>) {
  let emit: () => void = () => {};
  const live = createLiveTree(load, cb => (emit = cb));
  return { ...live, emit: () => emit() };
}

describe("live entity tree", () => {
  test("a server change event reloads the tree", async () => {
    let server = [loc("keller")];
    const load = vi.fn(async () => server);
    const { tree, refresh, emit } = setup(load);

    await refresh();
    expect(tree.value).toEqual([loc("keller")]);

    // a location is created elsewhere while the page stays open
    server = [loc("keller", [loc("led")])];
    emit();
    await vi.waitFor(() => expect(tree.value).toEqual(server));
    expect(load).toHaveBeenCalledTimes(2);
  });

  test("a failed reload keeps the last good tree", async () => {
    const load = vi
      .fn<() => Promise<TreeItem[] | null>>()
      .mockResolvedValueOnce([loc("keller")])
      .mockResolvedValueOnce(null);
    const { tree, refresh } = setup(load);

    await refresh();
    await refresh();
    expect(tree.value).toEqual([loc("keller")]);
  });

  test("a failed first load yields an empty tree", async () => {
    const { tree, refresh } = setup(async () => null);
    await refresh();
    expect(tree.value).toEqual([]);
  });

  test("changes during a load trigger exactly one follow-up load", async () => {
    const first = deferred<TreeItem[]>();
    const load = vi
      .fn<() => Promise<TreeItem[] | null>>()
      .mockReturnValueOnce(first.promise)
      .mockResolvedValueOnce([loc("newest")]);
    const { tree, refresh, emit } = setup(load);

    const done = refresh();
    emit();
    emit();
    emit();
    first.resolve([loc("stale")]);
    await done;

    expect(load).toHaveBeenCalledTimes(2);
    // the older response must not win
    expect(tree.value).toEqual([loc("newest")]);
  });

  test("a thrown error keeps the last good tree and still runs a queued reload", async () => {
    const first = deferred<TreeItem[] | null>();
    const load = vi
      .fn<() => Promise<TreeItem[] | null>>()
      .mockResolvedValueOnce([loc("keller")])
      .mockImplementationOnce(() => first.promise.then(() => Promise.reject(new TypeError("Failed to fetch"))))
      .mockResolvedValueOnce([loc("keller", [loc("led")])]);
    const { tree, refresh, emit } = setup(load);

    await refresh();
    const failing = refresh();
    emit(); // a change arrives while the failing load is in flight
    first.resolve(null);
    await expect(failing).resolves.toBeUndefined();

    expect(load).toHaveBeenCalledTimes(3);
    expect(tree.value).toEqual([loc("keller", [loc("led")])]);
  });
});
