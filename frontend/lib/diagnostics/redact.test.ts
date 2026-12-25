import { describe, expect, test } from "vitest";
import { redactText, sanitizeHeaders, sanitizePath } from "./redact";

const TOKEN = "JBSWY3DPEHPK3PXPJBSWY3DPEH";
const UUID = "3f2b8c1a-9d4e-4f6a-b7c8-1234567890ab";

describe("sanitizePath", () => {
  test("drops the origin and the fragment", () => {
    expect(sanitizePath("https://box.example.com/api/v1/status#frag")).toBe("/api/v1/status");
  });

  test("redacts every query value that is not known to be harmless", () => {
    const out = sanitizePath(
      `/api/v1/entities/${UUID}/attachments/${UUID}?access_token=${TOKEN}&attachmentToken=abc&q=my+passport&page=2`
    );
    expect(out).toBe(
      `/api/v1/entities/${UUID}/attachments/${UUID}?access_token=[redacted]&attachmentToken=[redacted]&q=[redacted]&page=2`
    );
  });

  test("redacts an invitation token carried in the path, but keeps an invitation id", () => {
    expect(sanitizePath("/api/v1/groups/invitations/shorttoken")).toBe("/api/v1/groups/invitations/[redacted]");
    expect(sanitizePath(`/api/v1/groups/invitations/${UUID}`)).toBe(`/api/v1/groups/invitations/${UUID}`);
  });

  test("redacts token-like path segments", () => {
    expect(sanitizePath(`/x/${TOKEN}`)).toBe("/x/[redacted]");
  });

  test("drops the probe cache-buster", () => {
    expect(sanitizePath("/api/v1/tags?_probe=123")).toBe("/api/v1/tags");
  });
});

describe("redactText", () => {
  test.each([
    `Authorization: Bearer ${TOKEN}`,
    `Bearer short123`,
    `session ${TOKEN} expired`,
    `key hb_abcDEF123 rejected`,
    `hbwi_zzz`,
    `{"password":"hunter2","token":"short123"}`,
    `password=hunter2&x=1`,
    `Cookie: hb.auth.session=true; other=short123`,
    `hb.auth.attachment_token=short123`,
    `jwt eyJhbGciOi.eyJzdWIiOi.c2ln`,
    `GET https://h/api?access_token=short123 failed`,
  ])("removes the secret from %s", input => {
    const out = redactText(input);
    for (const secret of [TOKEN, "short123", "hunter2", "abcDEF123", "zzz", "eyJzdWIiOi"]) {
      expect(out).not.toContain(secret);
    }
  });

  test.each([
    `{"Cookie":"foo=secretvalue"}`,
    `{"Set-Cookie": "sid=secretvalue; Path=/"}`,
    `{"password":"abc\\"secretvalue"}`,
    `{\\"password\\":\\"secretvalue\\"}`,
    `password=correct horse battery secretvalue`,
    `password: pa;ss,secretvalue`,
    `"password":"unterminated secretvalue`,
    `{"password_confirmation":"secretvalue"}`,
    `GET /login?password=abc)secretvalue&page=2`,
    `GET /login?password=abc'secretvalue`,
    `?password=correct secretvalue`,
    `{"password":"abc?x=123\\"secretvalue"}`,
    `{"url":"/a?q=1","token":"x?y=\\"secretvalue"}`,
    `password="abc"secretvalue`,
    `?q=abc)secretvalue`,
  ])("removes the whole credential from %s", input => {
    expect(redactText(input)).not.toContain("secretvalue");
  });

  test("keeps harmless query parameters and the fields after a quoted credential", () => {
    expect(redactText("GET /a?q=abc&page=2")).toBe("GET /a?q=[redacted]&page=2");
    expect(redactText(`{"password":"x y","name":"box"}`)).toBe(`{"password":[redacted],"name":"box"}`);
  });

  test("leaves no tail of a credential, whatever punctuation it holds", () => {
    const chars = [..."ab12 )(]}{'\"\\?&=;,#:%/"];
    let seed = 1;
    const next = (n: number) => (seed = (seed * 48271) % 2147483647) % n;
    const leaks: string[] = [];
    for (let i = 0; i < 2000; i++) {
      const value = Array.from({ length: next(10) }, () => chars[next(chars.length)]).join("") + "Zsecretvalue";
      const json = JSON.stringify({ password: value });
      for (const input of [`password=${value}`, `?password=${value}&page=2`, json, JSON.stringify(json)]) {
        if (redactText(input).includes("Zsecret")) leaks.push(input);
      }
    }
    expect(leaks).toEqual([]);
  });

  test("removes email addresses", () => {
    expect(redactText("user someone@example.com not found")).not.toContain("someone@example.com");
  });

  test("keeps ids and long function names, which a report needs", () => {
    const stack = `at callWithAsyncErrorHandling (/_nuxt/Bx81kQ2z.js:1:2) entity ${UUID}`;
    expect(redactText(stack)).toBe(stack);
  });

  test("redacts before truncating, so a cut cannot leave half a token", () => {
    const out = redactText(`${"a ".repeat(10)}${TOKEN}`, 30);
    expect(out).not.toContain(TOKEN.slice(0, 8));
  });
});

describe("sanitizeHeaders", () => {
  test("keeps only allowlisted headers", () => {
    const headers = new Headers({
      "Content-Type": "application/json",
      Authorization: TOKEN,
      Cookie: "a=b",
      "Set-Cookie": "a=b",
      "X-Tenant": UUID,
    });
    expect(sanitizeHeaders(headers)).toEqual({ "content-type": "application/json" });
  });
});
