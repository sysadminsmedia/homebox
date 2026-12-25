// Zero-dependency WebAuthn / Passkey browser helpers.
// Expects the unwrapped PublicKeyCredentialCreationOptions /
// PublicKeyCredentialRequestOptions object from the backend's `options` field.

export type SerializedRegistrationCredential = {
  id: string;
  rawId: string;
  type: PublicKeyCredentialType;
  authenticatorAttachment: AuthenticatorAttachment | null;
  response: {
    clientDataJSON: string;
    attestationObject: string;
    transports?: AuthenticatorTransport[];
  };
  clientExtensionResults: AuthenticationExtensionsClientOutputs;
};

export type SerializedAuthenticationCredential = {
  id: string;
  rawId: string;
  type: PublicKeyCredentialType;
  authenticatorAttachment: AuthenticatorAttachment | null;
  response: {
    clientDataJSON: string;
    authenticatorData: string;
    signature: string;
    userHandle: string | null;
  };
  clientExtensionResults: AuthenticationExtensionsClientOutputs;
};

type PublicKeyCredentialJSONStatics = typeof PublicKeyCredential & {
  parseCreationOptionsFromJSON?: (options: Record<string, unknown>) => PublicKeyCredentialCreationOptions;
  parseRequestOptionsFromJSON?: (options: Record<string, unknown>) => PublicKeyCredentialRequestOptions;
};

export function isWebAuthnSupported(): boolean {
  return typeof window !== "undefined" && window.isSecureContext && typeof window.PublicKeyCredential !== "undefined";
}

export async function isConditionalMediationAvailable(): Promise<boolean> {
  if (!isWebAuthnSupported()) return false;
  if (typeof PublicKeyCredential.isConditionalMediationAvailable !== "function") return false;
  try {
    return await PublicKeyCredential.isConditionalMediationAvailable();
  } catch {
    return false;
  }
}

export function base64UrlToBuffer(value: string): ArrayBuffer {
  const padded = value.replace(/-/g, "+").replace(/_/g, "/");
  const padLen = (4 - (padded.length % 4)) % 4;
  const binary = atob(padded + "=".repeat(padLen));
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i);
  }
  return bytes.buffer;
}

export function bufferToBase64Url(buffer: ArrayBuffer): string {
  const bytes = new Uint8Array(buffer);
  let binary = "";
  for (let i = 0; i < bytes.byteLength; i++) {
    binary += String.fromCharCode(bytes[i]!);
  }
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function toDescriptor(raw: Record<string, unknown>): PublicKeyCredentialDescriptor {
  return {
    id: base64UrlToBuffer(String(raw.id)),
    type: (raw.type as PublicKeyCredentialType) || "public-key",
    ...(Array.isArray(raw.transports) ? { transports: raw.transports as AuthenticatorTransport[] } : {}),
  };
}

export function parseCreationOptions(optionsJson: Record<string, unknown>): PublicKeyCredentialCreationOptions {
  const ctor = PublicKeyCredential as PublicKeyCredentialJSONStatics;
  if (typeof ctor.parseCreationOptionsFromJSON === "function") {
    return ctor.parseCreationOptionsFromJSON(optionsJson);
  }
  const user = optionsJson.user as Record<string, unknown>;
  const exclude = Array.isArray(optionsJson.excludeCredentials)
    ? (optionsJson.excludeCredentials as Record<string, unknown>[]).map(toDescriptor)
    : undefined;
  return {
    ...(optionsJson as unknown as PublicKeyCredentialCreationOptions),
    challenge: base64UrlToBuffer(String(optionsJson.challenge)),
    user: {
      ...(user as unknown as PublicKeyCredentialUserEntity),
      id: base64UrlToBuffer(String(user.id)),
    },
    ...(exclude ? { excludeCredentials: exclude } : {}),
  };
}

export function parseRequestOptions(optionsJson: Record<string, unknown>): PublicKeyCredentialRequestOptions {
  const ctor = PublicKeyCredential as PublicKeyCredentialJSONStatics;
  if (typeof ctor.parseRequestOptionsFromJSON === "function") {
    return ctor.parseRequestOptionsFromJSON(optionsJson);
  }
  const allow = Array.isArray(optionsJson.allowCredentials)
    ? (optionsJson.allowCredentials as Record<string, unknown>[]).map(toDescriptor)
    : undefined;
  return {
    ...(optionsJson as unknown as PublicKeyCredentialRequestOptions),
    challenge: base64UrlToBuffer(String(optionsJson.challenge)),
    ...(allow ? { allowCredentials: allow } : {}),
  };
}

export function serializeRegistrationCredential(cred: PublicKeyCredential): SerializedRegistrationCredential {
  const resp = cred.response as AuthenticatorAttestationResponse;
  const transports =
    typeof resp.getTransports === "function" ? (resp.getTransports() as AuthenticatorTransport[]) : undefined;
  return {
    id: cred.id,
    rawId: bufferToBase64Url(cred.rawId),
    type: cred.type as PublicKeyCredentialType,
    authenticatorAttachment: (cred.authenticatorAttachment as AuthenticatorAttachment | null) ?? null,
    response: {
      clientDataJSON: bufferToBase64Url(resp.clientDataJSON),
      attestationObject: bufferToBase64Url(resp.attestationObject),
      ...(transports ? { transports } : {}),
    },
    clientExtensionResults: cred.getClientExtensionResults(),
  };
}

export function serializeAuthenticationCredential(cred: PublicKeyCredential): SerializedAuthenticationCredential {
  const resp = cred.response as AuthenticatorAssertionResponse;
  return {
    id: cred.id,
    rawId: bufferToBase64Url(cred.rawId),
    type: cred.type as PublicKeyCredentialType,
    authenticatorAttachment: (cred.authenticatorAttachment as AuthenticatorAttachment | null) ?? null,
    response: {
      clientDataJSON: bufferToBase64Url(resp.clientDataJSON),
      authenticatorData: bufferToBase64Url(resp.authenticatorData),
      signature: bufferToBase64Url(resp.signature),
      userHandle: resp.userHandle ? bufferToBase64Url(resp.userHandle) : null,
    },
    clientExtensionResults: cred.getClientExtensionResults(),
  };
}

export async function createPasskeyCredential(
  publicKeyOptions: Record<string, unknown>
): Promise<SerializedRegistrationCredential> {
  const publicKey = parseCreationOptions(publicKeyOptions);
  const credential = await navigator.credentials.create({ publicKey });
  if (!credential || !(credential instanceof PublicKeyCredential)) {
    throw new Error("Passkey registration did not return a credential");
  }
  return serializeRegistrationCredential(credential);
}

export async function getPasskeyCredential(
  publicKeyOptions: Record<string, unknown>,
  opts?: { mediation?: CredentialMediationRequirement; signal?: AbortSignal }
): Promise<SerializedAuthenticationCredential> {
  const publicKey = parseRequestOptions(publicKeyOptions);
  const credential = await navigator.credentials.get({
    publicKey,
    ...(opts?.mediation ? { mediation: opts.mediation } : {}),
    ...(opts?.signal ? { signal: opts.signal } : {}),
  });
  if (!credential || !(credential instanceof PublicKeyCredential)) {
    throw new Error("Passkey sign-in did not return a credential");
  }
  return serializeAuthenticationCredential(credential);
}

export function isPasskeyCancelled(err: unknown): boolean {
  if (!err || typeof err !== "object") return false;
  const name = (err as { name?: string }).name;
  return name === "AbortError" || name === "NotAllowedError";
}

// Validates that an OAuth redirect target returned by the server uses an
// allowed scheme (https, or http only on loopback) before navigating.
export function isSafeOAuthRedirect(rawUrl: string): boolean {
  try {
    const u = new URL(rawUrl);
    if (u.protocol === "https:") return true;
    if (u.protocol === "http:") {
      const host = u.hostname.toLowerCase();
      return host === "localhost" || host === "127.0.0.1" || host === "[::1]" || host === "::1";
    }
    return false;
  } catch {
    return false;
  }
}
