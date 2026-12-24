import { describe, expect, test } from "vitest";
import { contactTarget } from "./contact-target";

const id = "7aefa6d0-909b-48c6-b625-545a792ec07a";

describe("contactTarget", () => {
  test.each([
    ["item", `/item/${id}`, { entity: id }],
    ["item subpage", `/item/${id}/edit`, { entity: id }],
    ["location", `/location/${id}`, { entity: id }],
    ["trailing slash", `/item/${id}/`, { entity: id }],
    ["custom base path", `/homebox/item/${id}`, { entity: id }],
    ["asset link", "/a/000-001", { assetId: "000-001" }],
    ["asset page", "/assets/42", { assetId: "42" }],
    ["asset link under a base path", "/homebox/a/000-001/", { assetId: "000-001" }],
    ["unrelated page", "/tags", {}],
    ["not an id", "/item/new", {}],
    ["not an asset id", "/a/abc", {}],
    ["nothing", null, {}],
    ["root", "/", {}],
  ])("%s", (_, path, want) => {
    expect(contactTarget(path)).toEqual(want);
  });
});
