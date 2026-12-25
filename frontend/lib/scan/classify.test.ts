import { describe, expect, test } from "vitest";
import { isProductFormat, parseAssetId, parseHomeboxTarget, scanDestination, stripBase } from "./classify";

const uuid = "0b6e4a4e-2f0e-4b0a-9a55-2f4f4a1d9c11";
const origin = "https://h.example";

describe("parseAssetId", () => {
  test.each(["QR_CODE", "DATA_MATRIX", "data_matrix", "CODE_128"])("accepts asset IDs from %s", format => {
    expect(parseAssetId("000-042", format)).toBe("000-042");
    expect(parseAssetId(" 42 ", format)).toBe("42");
    expect(parseAssetId("000042", format)).toBe("000042");
  });

  test("takes only the dashed form from Code 39", () => {
    expect(parseAssetId("000-042", "CODE_39")).toBe("000-042");
    expect(parseAssetId("42", "CODE_39")).toBeNull();
  });

  test.each(["ITF", "CODE_93", "CODABAR", "RSS_14", "EAN_8"])("never reads an asset ID from %s", format => {
    expect(parseAssetId("123456", format)).toBeNull();
    expect(parseAssetId("000-042", format)).toBeNull();
  });

  test.each(["000-000", "0", "12345678", "abc", "", "1-2", "000-042x"])("rejects %j", raw => {
    expect(parseAssetId(raw, "QR_CODE")).toBeNull();
  });
});

describe("isProductFormat", () => {
  test.each(["EAN_13", "EAN_8", "UPC_A", "UPC_E", "UPC_EAN_EXTENSION", "ean_8", "EAN-13"])("%s", format => {
    expect(isProductFormat(format)).toBe(true);
  });
  test.each(["QR_CODE", "DATA_MATRIX", "CODE_128"])("not %s", format => {
    expect(isProductFormat(format)).toBe(false);
  });
});

describe("stripBase", () => {
  test("removes the base with or without its trailing slash, ignoring case", () => {
    expect(stripBase("/homebox/a/1", "/homebox/")).toBe("/a/1");
    expect(stripBase("/homebox/a/1", "/homebox")).toBe("/a/1");
    expect(stripBase("/HOMEBOX/A/000-042", "/homebox/")).toBe("/A/000-042");
    expect(stripBase("/homebox", "/homebox/")).toBe("/");
  });

  test("only strips whole segments", () => {
    expect(stripBase("/homestead", "/home/")).toBe("/homestead");
  });

  test("leaves the root base alone", () => {
    expect(stripBase("/a/1", "/")).toBe("/a/1");
    expect(stripBase("/a/1", "")).toBe("/a/1");
  });
});

describe("scanDestination", () => {
  test("plain asset IDs from QR and DataMatrix go to the asset page", () => {
    for (const format of ["QR_CODE", "DATA_MATRIX"]) {
      expect(scanDestination("000-042", format)).toBe("/assets/000-042");
      expect(scanDestination("42", format)).toBe("/assets/42");
    }
    expect(scanDestination("000-042", "CODE_39")).toBe("/assets/000-042");
    expect(scanDestination("123456", "ITF")).toBeNull();
  });

  test("leaves product barcodes to the product lookup", () => {
    expect(scanDestination("96385074", "EAN_8")).toBeNull();
    expect(scanDestination("123456", "UPC_E")).toBeNull();
  });

  test("follows URLs and bare Homebox paths", () => {
    expect(scanDestination(`${origin}/tag/${uuid}`, "QR_CODE")).toBe(`/tag/${uuid}`);
    expect(scanDestination(`/tag/${uuid}`, "DATA_MATRIX")).toBe(`/tag/${uuid}`);
    expect(scanDestination("HTTPS://H.EXAMPLE/A/000-042", "QR_CODE")).toBe("/A/000-042");
    expect(scanDestination("h.example/item/abc", "DATA_MATRIX")).toBe("/item/abc");
  });

  test("strips the app base path", () => {
    expect(scanDestination("HTTPS://H.EXAMPLE/HOMEBOX/A/000-042", "QR_CODE", "/homebox/")).toBe("/A/000-042");
    expect(scanDestination("/homebox/location/abc", "QR_CODE", "/homebox/")).toBe("/location/abc");
  });

  test("rejects other text", () => {
    expect(scanDestination("hello", "QR_CODE")).toBeNull();
    expect(scanDestination("/etc/passwd", "QR_CODE")).toBeNull();
  });
});

describe("parseHomeboxTarget", () => {
  const opts = { origin, base: "/" };

  test.each([
    ["a", "asset"],
    ["item", "item"],
    ["location", "location"],
    ["tag", "tag"],
  ])("reads /%s/ URLs and paths", (segment, entityType) => {
    expect(parseHomeboxTarget(`${origin}/${segment}/${uuid}`, "qr_code", opts)).toEqual({ entityType, id: uuid });
    expect(parseHomeboxTarget(`/${segment}/${uuid}`, "data_matrix", opts)).toEqual({ entityType, id: uuid });
  });

  test("reads plain asset IDs", () => {
    expect(parseHomeboxTarget("000-042", "data_matrix", opts)).toEqual({ entityType: "asset", id: "000-042" });
  });

  test("strips the base and ignores case", () => {
    expect(parseHomeboxTarget("HTTPS://H.EXAMPLE/HOMEBOX/TAG/ABC", "qr_code", { origin, base: "/homebox/" })).toEqual({
      entityType: "tag",
      id: "ABC",
    });
  });

  test("rejects other origins, and every URL when the origin is unknown", () => {
    expect(parseHomeboxTarget("https://other.example/a/1", "qr_code", opts)).toBeNull();
    expect(parseHomeboxTarget(`${origin}/a/1`, "qr_code", {})).toBeNull();
    expect(parseHomeboxTarget("hello", "qr_code", opts)).toBeNull();
  });
});
