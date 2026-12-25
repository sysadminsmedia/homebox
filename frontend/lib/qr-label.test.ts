import { expect, test } from "vitest";
import { assetUrl, fitText, qrFileName } from "./qr-label";

test("assetUrl matches the /a/ links the server prints, under any base", () => {
  expect(assetUrl("https://h.example", "/", "000-042")).toBe("https://h.example/a/000-042");
  expect(assetUrl("https://h.example", "/homebox/", "000-042")).toBe("https://h.example/homebox/a/000-042");
});

test("qrFileName is safe and never empty", () => {
  expect(qrFileName("Cordless Drill / 18V")).toBe("cordless-drill-18v-qr.png");
  expect(qrFileName("Ärger")).toBe("ärger-qr.png");
  expect(qrFileName("///")).toBe("homebox-qr.png");
});

test("fitText ellipsizes to the width", () => {
  const measure = (s: string) => s.length * 10;
  expect(fitText("short", 100, measure)).toBe("short");
  expect(fitText("a much longer name", 60, measure)).toBe("a muc…");
});
