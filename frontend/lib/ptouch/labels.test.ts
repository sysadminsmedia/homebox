import { describe, expect, it, vi } from "vitest";

import { batchLabels } from "./labels";

describe("batchLabels", () => {
  it("renders each entity once, however many copies it needs", async () => {
    const render = vi.fn(async (id: string) => new Blob([id]));
    const labels = batchLabels(["a", "a", "b"], render);
    expect(render).not.toHaveBeenCalled();
    const blobs = [];
    for (const label of labels) blobs.push(await (await label()).text());
    expect(blobs).toEqual(["a", "a", "b"]);
    expect(render.mock.calls).toEqual([["a"], ["b"]]);
  });
});
