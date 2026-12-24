import { describe, expect, test } from "vitest";
import {
  assetIdFromInput,
  assetIdFromLabel,
  emptyTarget,
  gtinKeys,
  isBoxCodeField,
  matchesTarget,
  normalizeAssetId,
  parseEntityUrl,
} from "./target";

const ID = "0f8fad5b-d9cb-469f-a165-70867728950e";
const target = (patch: Partial<ReturnType<typeof emptyTarget>>) => ({ ...emptyTarget(), ...patch });

describe("asset ids", () => {
  test("normalises the printed forms", () => {
    for (const value of ["000-012", "#12", "12", "#000-012"]) {
      expect(normalizeAssetId(value)).toBe("12");
    }
    expect(normalizeAssetId("123-4567")).toBe("1234567");
    expect(normalizeAssetId("000-000")).toBeNull();
    expect(normalizeAssetId("abc")).toBeNull();
  });

  test("a label needs the dash or #, typed input may be six digits", () => {
    expect(assetIdFromLabel("000-012")).toBe("12");
    expect(assetIdFromLabel("#12")).toBe("12");
    expect(assetIdFromLabel("000012")).toBeNull();
    expect(assetIdFromLabel("12")).toBeNull();
    expect(assetIdFromInput("000012")).toBe("12");
    expect(assetIdFromInput("12")).toBeNull();
    expect(assetIdFromInput("123-4567")).toBe("1234567");
  });
});

describe("parseEntityUrl", () => {
  test("reads item, location and asset paths, with a subpath install", () => {
    expect(parseEntityUrl(`https://box.example/item/${ID.toUpperCase()}`)).toMatchObject({ kind: "entity", id: ID });
    expect(parseEntityUrl(`https://box.example/homebox/location/${ID}/`)).toMatchObject({ kind: "entity", id: ID });
    expect(parseEntityUrl("/a/000-012")).toEqual({ kind: "asset", id: "000-012", sameOrigin: true });
    expect(parseEntityUrl("BOX-12")).toBeNull();
    expect(parseEntityUrl("https://box.example/tags/abc")).toBeNull();
  });
});

describe("matchesTarget", () => {
  test("matches entity urls from any origin and bare uuids", () => {
    const t = target({ entityIds: [ID] });
    expect(matchesTarget(`https://elsewhere.example/item/${ID}`, t)).toBe(true);
    expect(matchesTarget(ID.toUpperCase(), t)).toBe(true);
    expect(matchesTarget("https://elsewhere.example/item/other", t)).toBe(false);
  });

  test("does not mistake digits for an asset id", () => {
    const t = target({ assetIds: ["12"] });
    expect(matchesTarget("000-012", t)).toBe(true);
    expect(matchesTarget("#12", t)).toBe(true);
    expect(matchesTarget("12", t)).toBe(false);
    expect(matchesTarget("000012", t)).toBe(false);
  });

  test("a foreign /a/ link must use the printed form", () => {
    const t = target({ assetIds: ["12"] });
    expect(matchesTarget("https://elsewhere.example/a/12", t)).toBe(false);
    expect(matchesTarget("https://elsewhere.example/a/000-012", t)).toBe(true);
    expect(matchesTarget("/a/12", t)).toBe(true);
  });

  test("matches codes ignoring case and space", () => {
    const t = target({ codes: ["Box-12"] });
    expect(matchesTarget("  box-12 ", t)).toBe(true);
    expect(matchesTarget("box-13", t)).toBe(false);
  });

  test("matches UPC codes reported as EAN-13", () => {
    expect(matchesTarget("0012345678905", target({ codes: ["012345678905"] }))).toBe(true);
    expect(matchesTarget("0012345000065", target({ codes: ["01234565"] }))).toBe(true);
    expect(gtinKeys("12")).toEqual([]);
  });

  test("an empty target matches nothing", () => {
    expect(matchesTarget("", emptyTarget())).toBe(false);
    expect(matchesTarget("anything", emptyTarget())).toBe(false);
  });
});

describe("isBoxCodeField", () => {
  test("accepts the spellings in use", () => {
    for (const name of ["Box Code", "box_code", "BoxCode", "box-code"]) {
      expect(isBoxCodeField(name)).toBe(true);
    }
    expect(isBoxCodeField("Box Color")).toBe(false);
  });
});
