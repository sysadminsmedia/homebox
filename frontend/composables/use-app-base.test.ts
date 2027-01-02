import { afterEach, describe, expect, it, vi } from "vitest";
import { scannedPathToRoute, stripAppBase, useAppBase, withAppBase } from "./use-app-base";

const setBase = (base?: string) => vi.stubGlobal("window", { __HOMEBOX_BASE__: base });

describe("app base", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("defaults to the root", () => {
    setBase(undefined);
    expect(useAppBase()).toBe("/");
    expect(withAppBase("/home")).toBe("/home");
    expect(stripAppBase("/home")).toBe("/home");
    expect(stripAppBase("/")).toBe("/");
  });

  it("adds the base to app paths", () => {
    setBase("/homebox/");
    expect(withAppBase("/home")).toBe("/homebox/home");
    expect(withAppBase("home")).toBe("/homebox/home");
    expect(withAppBase("/")).toBe("/homebox/");
  });

  it("removes the base from browser paths", () => {
    setBase("/homebox/");
    expect(stripAppBase("/homebox/item/1")).toBe("/item/1");
    expect(stripAppBase("/homebox/")).toBe("/");
    expect(stripAppBase("/homebox")).toBe("/");
    expect(stripAppBase("/homebox2/item/1")).toBe("/homebox2/item/1");
    expect(stripAppBase("/item/1")).toBe("/item/1");
  });

  it("cleans scanned paths after removing the base", () => {
    setBase("/my.app/");
    expect(scannedPathToRoute("/my.app/item/11-22")).toBe("/item/11-22");
    expect(scannedPathToRoute("/my.app/a/000-001<x>.")).toBe("/a/000-001x");
    expect(scannedPathToRoute("/MY.APP/A/000-001")).toBe("/A/000-001");
    setBase("/");
    expect(scannedPathToRoute("/item/11-22")).toBe("/item/11-22");
  });
});
