import { describe, expect, test } from "vitest";
import { componentChain, describeCrash, formatCrashReport, isRenderCrash } from "./errors";

const prod = (code: string | number) => `https://vuejs.org/error-reference/#runtime-${code}`;

describe("isRenderCrash", () => {
  test.each(["setup function", "render function", "component update", "async component loader"])("%s", info => {
    expect(isRenderCrash(info)).toBe(true);
  });

  test.each([0, 1, 13, 15])("production code %s", code => {
    expect(isRenderCrash(prod(code))).toBe(true);
  });

  test.each(["mounted hook", "native event handler", "watcher callback", "unmounted hook", "vnode hook"])(
    "not %s",
    info => {
      expect(isRenderCrash(info)).toBe(false);
    }
  );

  test.each(["m", "um", 3, 5, 6, 10, 11, 14, 16])("not production code %s", code => {
    expect(isRenderCrash(prod(code))).toBe(false);
  });
});

describe("describeCrash", () => {
  const error = new Error("cannot read token=abc123 of undefined");

  test("redacts the message, stack and route", () => {
    error.stack = "Error: token=abc123\n    at render (https://h/_nuxt/a.js:1:1)";
    const details = describeCrash(error, { route: "/?token=abc123", info: "render function" });
    const report = formatCrashReport(details, { app: "build1", server: "v1 (abc)" });
    expect(report).not.toContain("abc123");
    expect(report).toContain("App build: build1");
    expect(details.route).toBe("/?token=[redacted]");
  });

  test("copes with a thrown string", () => {
    expect(describeCrash("boom").message).toBe("boom");
  });
});

describe("componentChain", () => {
  test("lists names from the failing component outwards", () => {
    const chain = componentChain({ $options: { __name: "Card" }, $parent: { $options: { __name: "search" } } });
    expect(chain).toBe("Card < search");
  });
});
