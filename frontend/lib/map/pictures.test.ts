import { describe, expect, test } from "vitest";
import { blobOf, headerSize, pictureType, startsWithSvgRoot } from "./pictures";

// A PNG header for a 300 by 200 picture: signature, IHDR length and name, then width and height.
const png = new Uint8Array(24);
png.set([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a], 0);
png.set([0, 0, 0, 13, 0x49, 0x48, 0x44, 0x52], 8);
new DataView(png.buffer).setUint32(16, 300);
new DataView(png.buffer).setUint32(20, 200);

describe("headerSize", () => {
  test("reads a PNG's size from its header", () => {
    expect(headerSize(png)).toEqual({ w: 300, h: 200 });
  });

  test("is null for bytes that are not a picture", () => {
    expect(headerSize(new Uint8Array(40))).toBeNull();
  });
});

describe("pictureType", () => {
  test("tells a PNG from its first bytes", async () => {
    expect(await pictureType(new Blob([png]))).toBe("image/png");
  });

  test("tells an SVG labelled as text, with or without an xml line", async () => {
    expect(
      await pictureType(new Blob(['<svg xmlns="http://www.w3.org/2000/svg"></svg>'], { type: "text/plain" }))
    ).toBe("image/svg+xml");
    expect(await pictureType(new Blob(['<?xml version="1.0"?>\n<svg></svg>']))).toBe("image/svg+xml");
    expect(await pictureType(new Blob([`<!-- ${"x".repeat(900)} -->\n<svg></svg>`]))).toBe("image/svg+xml");
  });

  test("is null for anything else", async () => {
    expect(await pictureType(new Blob(["hello"]))).toBeNull();
  });

  test("reads the root after a declaration, comments and a doctype", async () => {
    const doc = '<?xml version="1.0"?>\n<!-- a -->\n<!-- b -->\n<!DOCTYPE svg>\n<SVG xmlns="x"></SVG>';
    expect(await pictureType(new Blob([doc]))).toBe("image/svg+xml");
  });

  test("is null for an unfinished comment, or a root that only starts with svg", async () => {
    expect(await pictureType(new Blob(["<!-- never closed <svg></svg>"]))).toBeNull();
    expect(await pictureType(new Blob(["<svgfoo></svgfoo>"]))).toBeNull();
    expect(await pictureType(new Blob(["<p></p>"]))).toBeNull();
  });

  test("answers at once for many comments that are not followed by an svg", () => {
    const started = Date.now();
    expect(startsWithSvgRoot("<!---->".repeat(5000) + "<p></p>")).toBe(false);
    expect(Date.now() - started).toBeLessThan(500);
  });
});

describe("blobOf", () => {
  test("reads a base64 data URL back as bytes", async () => {
    const b = blobOf("data:text/plain;base64,aGk=");
    expect([await b.text(), b.type]).toEqual(["hi", "text/plain"]);
  });
});
