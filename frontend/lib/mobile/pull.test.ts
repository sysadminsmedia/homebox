import { describe, expect, it } from "vitest";
import { classifyPull, isRefreshableRoute, PULL_MAX } from "./pull";

describe("classifyPull", () => {
  it("waits for enough travel", () => {
    expect(classifyPull(2, 3, false)).toEqual({ kind: "undecided" });
  });

  it("cancels scrolls and swipes", () => {
    expect(classifyPull(0, -20, false)).toEqual({ kind: "cancelled" });
    expect(classifyPull(30, 10, false)).toEqual({ kind: "cancelled" });
  });

  it("damps and caps a downward pull", () => {
    expect(classifyPull(0, 40, false)).toEqual({ kind: "pulling", distance: 20 });
    expect(classifyPull(0, 1000, true)).toEqual({ kind: "pulling", distance: PULL_MAX });
    expect(classifyPull(0, -10, true)).toEqual({ kind: "pulling", distance: 0 });
  });
});

describe("isRefreshableRoute", () => {
  it.each([
    "/home",
    "/search",
    "/locations",
    "/tags",
    "/maintenance",
    "/item/1",
    "/item/1/maintenance",
    "/location/1",
    "/tag/1",
    "/warranties",
    "/insurance",
    "/value",
    "/box",
  ])("accepts %s", path => expect(isRefreshableRoute(path)).toBe(true));

  it.each([
    "/profile",
    "/item/1/edit",
    "/location/1/edit",
    "/collection/settings",
    "/templates",
    "/quick-add",
    "/box-finder",
    "/box/labels",
    "/diagnostics",
  ])("rejects %s", path => expect(isRefreshableRoute(path)).toBe(false));
});
