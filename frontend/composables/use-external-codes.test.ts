import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, test } from "vitest";
import { externalCodeChange, matchHomeboxLink, normalizeExternalCode } from "./use-external-codes";

const ID = "0b7e6c1e-3c8a-4f4e-9d0e-6c2f1a7b9e01";

describe("matchHomeboxLink", () => {
  test("labels and page QR codes Homebox creates", () => {
    expect(matchHomeboxLink(`https://hb.example/item/${ID}`)).toEqual({ kind: "item", id: ID, path: `/item/${ID}` });
    expect(matchHomeboxLink(`https://hb.example/location/${ID}`)?.kind).toBe("location");
    expect(matchHomeboxLink(`https://hb.example/tag/${ID}`)?.kind).toBe("tag");
    expect(matchHomeboxLink(`https://hb.example/a/000-123`)).toEqual({
      kind: "asset",
      id: "000-123",
      path: "/a/000-123",
    });
  });

  test("older links, sub-pages, other hosts, sub-path installs", () => {
    expect(matchHomeboxLink(`http://192.168.1.5:3100/label/${ID}`)?.kind).toBe("label");
    expect(matchHomeboxLink(`https://hb.example/item/${ID}/edit`)?.kind).toBe("item");
    expect(matchHomeboxLink(`https://hb.example/homebox/location/${ID}`)?.path).toBe(`/homebox/location/${ID}`);
    expect(matchHomeboxLink(`https://hb.example/assets/000123`)).toEqual({
      kind: "asset",
      id: "000123",
      path: "/assets/000123",
    });
    expect(matchHomeboxLink(`hb.example/template/${ID}`)?.kind).toBe("template");
    expect(matchHomeboxLink(`https://hb.example/item/${ID.toUpperCase()}?x=1#y`)?.id).toBe(ID);
  });

  test("everything else is not a Homebox link", () => {
    for (const code of [
      "000001",
      "000-001",
      "4006381333931",
      "ABC-123",
      "https://shop.example/items",
      "https://example.com/home",
      "https://shop.example/a/sale",
      "https://shop.example/item/blue",
      "https://acme.example/tag/7781",
      `acme://item/${ID}`,
      `/item/${ID}`,
    ]) {
      expect(matchHomeboxLink(code), code).toBeNull();
    }
  });

  test("scanner suffixes are ignored", () => {
    expect(matchHomeboxLink(`https://hb.example/item/${ID}\r\n`)?.id).toBe(ID);
    expect(normalizeExternalCode(" x\t")).toBe("x");
  });
});

// Same cases as the backend (repo_entity_external_code_test.go), so the scanner
// and the server agree on what is a Homebox link and how codes are trimmed.
describe("shared fixtures with the backend", () => {
  const fixtures = JSON.parse(
    readFileSync(resolve(__dirname, "../../backend/internal/data/repo/testdata/homebox_links.json"), "utf8")
  ) as { links: string[]; notLinks: string[]; normalize: [string, string][] };

  test.each(fixtures.links)("link: %j", code => {
    expect(matchHomeboxLink(code)).not.toBeNull();
  });
  test.each(fixtures.notLinks)("not a link: %j", code => {
    expect(matchHomeboxLink(code)).toBeNull();
  });
  test.each(fixtures.normalize)("normalize %j", (raw, want) => {
    expect(normalizeExternalCode(raw)).toBe(want);
  });
});

describe("externalCodeChange", () => {
  test("unchanged codes are omitted, changes and clears are sent", () => {
    expect(externalCodeChange("ABC", "ABC")).toBeUndefined();
    expect(externalCodeChange(" ABC\n", "ABC")).toBeUndefined();
    expect(externalCodeChange("", null)).toBeUndefined();
    expect(externalCodeChange("", undefined)).toBeUndefined();
    expect(externalCodeChange("NEW", "ABC")).toBe("NEW");
    expect(externalCodeChange("", "ABC")).toBe("");
    expect(externalCodeChange("NEW", null)).toBe("NEW");
  });
});
