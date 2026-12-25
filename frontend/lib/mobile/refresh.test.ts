import { describe, expect, it, vi } from "vitest";
import { shallowRef } from "vue";
import { createLiveTree } from "../../components/Location/Tree/live-tree";
import { createDataRefresh, createRefreshRegistry } from "./refresh";

describe("refresh registry", () => {
  it("reports a failed handler without stopping the others", async () => {
    const registry = createRefreshRegistry();
    const ok = vi.fn().mockResolvedValue(undefined);
    registry.register(() => {
      throw new Error("offline");
    });
    registry.register(ok);

    expect(await registry.run()).toBe(false);
    expect(ok).toHaveBeenCalledOnce();
  });

  it("forgets unregistered handlers", async () => {
    const registry = createRefreshRegistry();
    const handler = vi.fn().mockResolvedValue(undefined);
    registry.register(handler)();

    expect(await registry.run()).toBe(true);
    expect(handler).not.toHaveBeenCalled();
  });
});

describe("live tree refresh", () => {
  it("keeps the tree and reports the failure when a reload fails", async () => {
    const load = vi.fn().mockResolvedValueOnce([]).mockRejectedValueOnce(new Error("offline"));
    const { tree, refresh, failed } = createLiveTree(load, () => {});

    await refresh();
    expect(failed.value).toBe(false);
    const loaded = tree.value;
    await refresh();
    expect(failed.value).toBe(true);
    expect(tree.value).toBe(loaded);
  });
});

describe("data refresh", () => {
  function deferred() {
    let resolve: (value: string) => void = () => {};
    const promise = new Promise<string>(r => (resolve = r));
    return { promise, resolve };
  }

  it("assigns the response", async () => {
    const target = { value: "old" };
    await createDataRefresh(target, async () => "new").handler();
    expect(target.value).toBe("new");
  });

  it("does not undo a reload that replaced the data while it was loading", async () => {
    const target = shallowRef(["entry"]);
    let respond: (value: string[]) => void = () => {};
    const running = createDataRefresh(target, () => new Promise<string[]>(r => (respond = r))).handler();

    await new Promise(resolve => setTimeout(resolve)); // the request is out
    target.value = []; // the reload after deleting the entry
    respond(["entry"]); // the answer from before the deletion
    await running;

    expect(target.value).toEqual([]);
  });

  it.each(["disposed", "moved on"])("drops a response that arrives after the page is %s", async how => {
    const target = { value: "old" };
    const response = deferred();
    let key = 1;
    const refresh = createDataRefresh(
      target,
      () => response.promise,
      () => key
    );

    const running = refresh.handler();
    if (how === "disposed") refresh.dispose();
    else key = 2;
    response.resolve("stale");
    await running;

    expect(target.value).toBe("old");
  });
});

describe("createDataRefresh beside the page's own load", () => {
  it("starts only once that load has landed, so it cannot be undone by it", async () => {
    const target = { value: "shown" };
    let finishOwnLoad!: () => void;
    const settled = () =>
      new Promise<void>(resolve => {
        finishOwnLoad = () => {
          target.value = "older";
          resolve();
        };
      });
    const load = vi.fn(async () => "newer");

    const pull = createDataRefresh(target, load, () => null, settled).handler();
    await Promise.resolve();
    expect(load).not.toHaveBeenCalled();

    finishOwnLoad();
    await pull;
    expect(target.value).toBe("newer");
  });
});
