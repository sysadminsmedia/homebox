import { describe, expect, it } from "vitest";
import {
  base64UrlToBuffer,
  bufferToBase64Url,
  isPasskeyCancelled,
  isSafeOAuthRedirect,
  serializeAuthenticationCredential,
  serializeRegistrationCredential,
} from "./webauthn";

describe("webauthn helpers", () => {
  it("round-trips base64url buffers", () => {
    const original = new Uint8Array([0, 1, 2, 251, 252, 253, 254, 255]);
    const encoded = bufferToBase64Url(original.buffer);
    expect(encoded).not.toMatch(/[+/=]/);
    const decoded = new Uint8Array(base64UrlToBuffer(encoded));
    expect(Array.from(decoded)).toEqual(Array.from(original));
  });

  it("serializes registration and authentication credentials with nullable userHandle", () => {
    const rawId = new Uint8Array([1, 2, 3, 4]).buffer;
    const regCred = {
      id: "AQIDBA",
      rawId,
      type: "public-key",
      authenticatorAttachment: "platform",
      response: {
        clientDataJSON: new Uint8Array([5, 6]).buffer,
        attestationObject: new Uint8Array([7, 8]).buffer,
        getTransports: () => ["internal"],
      },
      getClientExtensionResults: () => ({}),
    } as unknown as PublicKeyCredential;

    const regOut = serializeRegistrationCredential(regCred);
    expect(regOut.rawId).toBe("AQIDBA");
    expect(regOut.response.transports).toEqual(["internal"]);

    const authCred = {
      id: "AQIDBA",
      rawId,
      type: "public-key",
      authenticatorAttachment: null,
      response: {
        clientDataJSON: new Uint8Array([5, 6]).buffer,
        authenticatorData: new Uint8Array([7, 8]).buffer,
        signature: new Uint8Array([9, 10]).buffer,
        userHandle: null,
      },
      getClientExtensionResults: () => ({}),
    } as unknown as PublicKeyCredential;

    const authOut = serializeAuthenticationCredential(authCred);
    expect(authOut.response.userHandle).toBeNull();
    expect(authOut.authenticatorAttachment).toBeNull();
  });

  it("detects passkey cancellation errors", () => {
    expect(isPasskeyCancelled({ name: "AbortError" })).toBe(true);
    expect(isPasskeyCancelled({ name: "NotAllowedError" })).toBe(true);
    expect(isPasskeyCancelled({ name: "InvalidStateError" })).toBe(false);
    expect(isPasskeyCancelled(null)).toBe(false);
  });

  it("validates safe OAuth redirect schemes", () => {
    expect(isSafeOAuthRedirect("https://claude.ai/callback?code=abc")).toBe(true);
    expect(isSafeOAuthRedirect("http://127.0.0.1:9999/cb?code=abc")).toBe(true);
    expect(isSafeOAuthRedirect("http://localhost:4444/cb")).toBe(true);
    expect(isSafeOAuthRedirect("http://[::1]:4444/cb")).toBe(true);
    expect(isSafeOAuthRedirect("http://evil.example/cb")).toBe(false);
    expect(isSafeOAuthRedirect("javascript:alert(1)")).toBe(false);
    expect(isSafeOAuthRedirect("not-a-url")).toBe(false);
  });
});
