import { createHash, randomBytes } from "node:crypto";
import { expect, test } from "@playwright/test";

// Requests the service worker makes are out of reach of page.route.
test.use({ serviceWorkers: "block" });

function base64url(buf: Buffer): string {
  return buf.toString("base64").replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "");
}

function makePKCE(): { verifier: string; challenge: string } {
  const verifier = base64url(randomBytes(32));
  const challenge = base64url(createHash("sha256").update(verifier).digest());
  return { verifier, challenge };
}

test.describe("Passkeys & unified MCP OAuth", () => {
  test.skip(({ browserName }) => browserName !== "chromium", "WebAuthn virtual authenticator requires Chromium CDP");
  test.skip(() => process.env.E2E_PASSKEYS !== "true", "Requires dedicated non-demo server (task test:e2e:passkeys)");

  test("registers, authenticates, updates last-used, deletes passkey, and completes MCP OAuth", async ({
    page,
    request,
    baseURL,
  }) => {
    const origin = baseURL ?? "http://localhost:7745";

    // Sanity check: dedicated server must NOT be in demo mode and must have passkeys initialized.
    const statusRes = await request.get(`${origin}/api/v1/status`);
    expect(statusRes.ok()).toBeTruthy();
    const statusBody = await statusRes.json();
    expect(statusBody.demo).toBe(false);
    expect(statusBody.passkeys?.enabled).toBe(true);
    expect(statusBody.passkeys?.initialized).toBe(true);

    // Attach Chromium virtual CTAP2 authenticator with resident keys + UV.
    const cdp = await page.context().newCDPSession(page);
    await cdp.send("WebAuthn.enable");
    await cdp.send("WebAuthn.addVirtualAuthenticator", {
      options: {
        protocol: "ctap2",
        transport: "internal",
        hasResidentKey: true,
        hasUserVerification: true,
        isUserVerified: true,
        automaticPresenceSimulation: true,
      },
    });

    const email = `passkey-${Date.now()}@example.com`;
    const password = "StrongPasskeyE2EPassword!123";

    // 1. Register a fresh user via API.
    const regRes = await request.post(`${origin}/api/v1/users/register`, {
      data: {
        name: "Passkey E2E User",
        email,
        password,
      },
    });
    expect(regRes.ok()).toBeTruthy();

    // 2. Log in with password via UI.
    await page.goto("/");
    await expect(page.locator("input#login-username")).toHaveAttribute("autocomplete", "username webauthn");
    await page.fill("input#login-username", email);
    await page.fill("input#login-password", password);
    await page.click("button[type='submit']");
    await expect(page).toHaveURL(/\/home$/);

    // 3. Register a passkey on /profile.
    await page.goto("/profile");
    await page.getByTestId("add-passkey-button").click();
    await page.getByTestId("passkey-name-input").locator("input").fill("Laptop Touch ID");
    await page.getByTestId("passkey-submit-button").click();

    const row = page.getByTestId("passkey-row").first();
    await expect(row).toBeVisible();
    await expect(row).toContainText("Laptop Touch ID");

    // 4. Clear cookies to simulate a fresh logged-out browser.
    await page.context().clearCookies();

    // 5. Authenticate via explicit "Sign in with a passkey" button.
    await page.goto("/");
    await expect(page.getByTestId("passkey-login-button")).toBeVisible();
    await page.getByTestId("passkey-login-button").click();
    await expect(page).toHaveURL(/\/home$/);

    // 6. Verify lastUsedAt was recorded.
    await page.goto("/profile");
    await expect(page.getByTestId("passkey-row").first()).not.toContainText("Never used");

    // 7. Invalid MCP OAuth request renders error card without XSS or auto-redirect.
    await page.goto("/?oauth_error=invalid_request");
    await expect(page.getByTestId("oauth-consent-card")).toBeVisible();
    await expect(page.getByText("Unable to continue")).toBeVisible();

    // 8. Full unified MCP OAuth flow using passkey sign-in + harmonized consent card.
    const clientRes = await request.post(`${origin}/mcp/oauth/register`, {
      data: {
        client_name: "<b>Untrusted Client</b>",
        redirect_uris: ["http://127.0.0.1:19876/callback"],
        grant_types: ["authorization_code"],
        response_types: ["code"],
        token_endpoint_auth_method: "none",
      },
    });
    expect(clientRes.status()).toBe(201);
    const client = await clientRes.json();

    const { verifier, challenge } = makePKCE();
    const state = base64url(randomBytes(16));
    const authUrl = new URL(`${origin}/mcp/oauth/authorize`);
    authUrl.searchParams.set("response_type", "code");
    authUrl.searchParams.set("client_id", client.client_id);
    authUrl.searchParams.set("redirect_uri", "http://127.0.0.1:19876/callback");
    authUrl.searchParams.set("code_challenge", challenge);
    authUrl.searchParams.set("code_challenge_method", "S256");
    authUrl.searchParams.set("state", state);

    await page.context().clearCookies();
    await page.goto(authUrl.toString());
    await expect(page).toHaveURL(/\/\?oauth_request=/);
    await expect(page.getByTestId("oauth-login-banner")).toBeVisible();
    // Ensure client_name is plain-text escaped, not interpreted as HTML.
    await expect(page.getByTestId("oauth-login-banner")).toContainText("<b>Untrusted Client</b>");

    await page.getByTestId("passkey-login-button").click();
    await expect(page.getByTestId("oauth-consent-card")).toBeVisible();
    await expect(page.getByTestId("oauth-client-name")).toHaveText("<b>Untrusted Client</b>");
    await expect(page.getByTestId("oauth-redirect-host")).toContainText("127.0.0.1");

    // Scope checkboxes start with only inventory:read checked; selecting all grants every domain.
    await expect(page.getByTestId("oauth-scope-checkbox-inventory:read")).toBeChecked();
    await expect(page.getByTestId("oauth-scope-checkbox-inventory:write")).not.toBeChecked();
    await expect(page.getByTestId("oauth-scope-checkbox-account:write")).not.toBeChecked();

    await page.getByTestId("oauth-scopes-toggle-all").click();
    await expect(page.getByTestId("oauth-scope-checkbox-inventory:delete")).toBeChecked();
    await expect(page.getByTestId("oauth-scope-checkbox-inventory:read")).toBeDisabled();
    await expect(page.getByTestId("oauth-scope-checkbox-inventory:write")).toBeDisabled();
    await expect(page.getByTestId("oauth-scope-checkbox-account:write")).toBeChecked();
    await expect(page.getByTestId("oauth-scope-checkbox-groups:delete")).toBeChecked();
    await expect(page.getByTestId("oauth-scope-checkbox-notifiers:delete")).toBeChecked();

    // Unchecking one domain removes it while leaving the rest selected.
    await page.getByTestId("oauth-scope-checkbox-notifiers:delete").click();
    await expect(page.getByTestId("oauth-scope-checkbox-notifiers:read")).not.toBeChecked();
    await expect(page.getByTestId("oauth-scope-checkbox-notifiers:write")).not.toBeChecked();

    // Intercept the final redirect to the loopback callback URL.
    let callbackUrl = "";
    await page.route("http://127.0.0.1:19876/**", route => {
      callbackUrl = route.request().url();
      return route.fulfill({ status: 200, contentType: "text/plain", body: "ok" });
    });

    await page.getByTestId("oauth-allow-button").click();
    await expect.poll(() => callbackUrl).not.toBe("");
    const parsedCallback = new URL(callbackUrl);
    expect(parsedCallback.searchParams.get("state")).toBe(state);
    const authCode = parsedCallback.searchParams.get("code");
    expect(authCode).toBeTruthy();

    // Verify the issued token carries the exact scopes chosen on the consent screen.
    const tokRes = await request.post(`${origin}/mcp/oauth/token`, {
      form: {
        grant_type: "authorization_code",
        code: authCode!,
        code_verifier: verifier,
        client_id: client.client_id,
        redirect_uri: "http://127.0.0.1:19876/callback",
      },
    });
    expect(tokRes.ok()).toBeTruthy();
    const tokBody = await tokRes.json();
    expect(tokBody.scope).toBe("inventory:delete account:write groups:delete");

    // 8b. OAuth cancel returns access_denied; switch-account logs out and shows login screen.
    const { challenge: denyChallenge } = makePKCE();
    const denyState = base64url(randomBytes(16));
    const denyAuthUrl = new URL(`${origin}/mcp/oauth/authorize`);
    denyAuthUrl.searchParams.set("response_type", "code");
    denyAuthUrl.searchParams.set("client_id", client.client_id);
    denyAuthUrl.searchParams.set("redirect_uri", "http://127.0.0.1:19876/callback");
    denyAuthUrl.searchParams.set("code_challenge", denyChallenge);
    denyAuthUrl.searchParams.set("code_challenge_method", "S256");
    denyAuthUrl.searchParams.set("state", denyState);

    await page.goto(denyAuthUrl.toString());
    await expect(page.getByTestId("oauth-consent-card")).toBeVisible();
    await page.getByTestId("oauth-switch-account-button").click();
    await expect(page.getByTestId("oauth-login-banner")).toBeVisible();
    await page.getByTestId("passkey-login-button").click();
    await expect(page.getByTestId("oauth-consent-card")).toBeVisible();

    let denyCallbackUrl = "";
    await page.route("http://127.0.0.1:19876/**", route => {
      denyCallbackUrl = route.request().url();
      return route.fulfill({ status: 200, contentType: "text/plain", body: "denied" });
    });
    await page.getByTestId("oauth-cancel-button").click();
    await expect.poll(() => denyCallbackUrl).not.toBe("");
    const parsedDeny = new URL(denyCallbackUrl);
    expect(parsedDeny.searchParams.get("error")).toBe("access_denied");
    expect(parsedDeny.searchParams.get("state")).toBe(denyState);

    // 9. Delete passkey from /profile (allowed because user has password fallback).
    await page.goto("/profile");
    await page.getByTestId("passkey-delete-button").first().click();
    await page.getByRole("button", { name: "Confirm" }).last().click();
    await expect(page.getByTestId("passkey-row")).toHaveCount(0);
  });
});
