import { describe, expect, test } from "vitest";
import { useTreeState } from "./tree-state";

// Leaving the tree page and coming back mounts it again, and every mount asks
// for its state by the same key (#1577).
describe("the tree remembers its view across a revisit", () => {
  test("what was expanded survives a second mount", () => {
    useTreeState("revisit-tree").value["abc12345"] = true;

    expect(useTreeState("revisit-tree").value["abc12345"]).toBe(true);
    expect(useTreeState("other-tree").value["abc12345"]).toBeUndefined();
  });
});
