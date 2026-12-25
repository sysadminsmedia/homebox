import { describe, expect, test } from "vitest";
import { categorize, isPass } from "./categorize";

const json = "application/json; charset=utf-8";

describe("categorize", () => {
  test.each([
    [{ status: 200, contentType: json }, "ok"],
    [{ status: 204 }, "unexpected_content"],
    [{ status: 200, contentType: "text/html" }, "unexpected_content"],
    [{ status: 401, contentType: json }, "unauthorized"],
    [{ status: 403, contentType: json }, "forbidden"],
    [{ status: 404 }, "not_found"],
    [{ status: 429 }, "rate_limited"],
    [{ status: 422 }, "client_error"],
    [{ status: 500 }, "server_error"],
    [{ status: 502, contentType: "text/html" }, "server_error"],
    [{ errorName: "AbortError" }, "timeout"],
    [{ errorName: "TimeoutError" }, "timeout"],
    [{ errorName: "TypeError" }, "network"],
    [{ errorName: "TypeError", online: false }, "offline"],
  ] as const)("%o is %s", (input, expected) => {
    expect(categorize(input)).toBe(expected);
  });

  test("only ok passes", () => {
    expect(isPass("ok")).toBe(true);
    expect(isPass("unexpected_content")).toBe(false);
    expect(isPass("unauthorized")).toBe(false);
  });
});
