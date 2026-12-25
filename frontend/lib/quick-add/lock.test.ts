import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { exclusively } from "./lock";

let data: Map<string, string>;
/** The next reads miss what was written, like a tab that has not heard of it yet. */
let blind = 0;

beforeEach(() => {
  data = new Map();
  blind = 0;
  vi.stubGlobal("navigator", {});
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => (blind-- > 0 ? null : (data.get(key) ?? null)),
    setItem: (key: string, value: string) => void data.set(key, value),
    removeItem: (key: string) => void data.delete(key),
  });
});
afterEach(() => vi.unstubAllGlobals());

const turn = () => exclusively("x", async granted => granted);

describe("exclusively without Web Locks", () => {
  it("gives the turn to one of two tabs that both found it free", async () => {
    blind = 2;
    expect(await Promise.all([turn(), turn()])).toEqual([false, true]);
  });

  it("turns others away until the holder is done", async () => {
    let done!: () => void;
    const holding = exclusively("x", () => new Promise<void>(resolve => (done = resolve)));
    await vi.waitFor(() => expect(done).toBeDefined());
    expect(await turn()).toBe(false);
    done();
    await holding;
    expect(await turn()).toBe(true);
  });

  it("ignores the claim of a tab that is long gone", async () => {
    data.set("x/claim", JSON.stringify({ id: "gone", until: Date.now() - 1 }));
    expect(await turn()).toBe(true);
  });
});
