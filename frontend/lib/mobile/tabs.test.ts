import { describe, expect, it } from "vitest";
import { resolveCenterAction, resolvePrimaryTab } from "./tabs";

describe("mobile tab preferences", () => {
  it("defaults to Add and Locations", () => {
    expect(resolveCenterAction(undefined)).toBe("add");
    expect(resolvePrimaryTab(undefined)).toBe("locations");
    expect(resolveCenterAction("nope")).toBe("add");
    expect(resolvePrimaryTab(null)).toBe("locations");
  });

  it("keeps a valid choice", () => {
    expect(resolveCenterAction("scan")).toBe("scan");
    expect(resolvePrimaryTab("tags")).toBe("tags");
  });
});
