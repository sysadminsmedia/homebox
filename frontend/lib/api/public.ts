import { BaseAPI, baseRoute, route } from "./base";
import type { ContactTarget } from "../contact-target";
import type { SerializedAuthenticationCredential } from "../webauthn";
import type {
  APISummary,
  ForgotPasswordRequest,
  LoginForm,
  PublicContact,
  ResetPasswordRequest,
  TokenResponse,
  UserRegistration,
} from "./types/data-contracts";

export type PasskeyStatus = {
  enabled: boolean;
  initialized: boolean;
};

export type APISummaryWithPasskeys = APISummary & {
  passkeys?: PasskeyStatus;
};

export type PasskeyChallengeResponse = {
  challengeId: string;
  options: Record<string, unknown>;
};

export type OAuthRequestMeta = {
  clientName: string;
  redirectHost: string;
  sessionEmail?: string;
  consentNonce?: string;
  expiresAt: string;
};

export type OAuthRedirectResponse = {
  redirectUrl: string;
};

export type StatusResult = {
  health: boolean;
  versions: string[];
  title: string;
  message: string;
};

export class PublicApi extends BaseAPI {
  public status() {
    return this.http.get<APISummaryWithPasskeys>({ url: route("/status") });
  }

  public contact(target: ContactTarget) {
    return this.http.get<PublicContact>({ url: route("/public/contact", target) });
  }

  public login(username: string, password: string, stayLoggedIn = false) {
    return this.http.post<LoginForm, TokenResponse>({
      url: route("/users/login"),
      body: {
        username,
        password,
        stayLoggedIn,
      },
    });
  }

  /** Logout helper on PublicApi so OAuth account switching does not trigger
   * UserClient's 401 redirect interceptor that would drop ?oauth_request=. */
  public logout() {
    return this.http.post<object, void>({
      url: route("/users/logout"),
      body: {},
    });
  }

  public passkeyLoginBegin(signal?: AbortSignal) {
    return this.http.post<object, PasskeyChallengeResponse>({
      url: route("/users/login/passkey/begin"),
      body: {},
      signal,
    });
  }

  public passkeyLoginFinish(
    challengeId: string,
    credential: SerializedAuthenticationCredential,
    stayLoggedIn = false,
    signal?: AbortSignal
  ) {
    return this.http.post<
      { challengeId: string; stayLoggedIn: boolean; credential: SerializedAuthenticationCredential },
      TokenResponse
    >({
      url: route("/users/login/passkey/finish"),
      body: { challengeId, stayLoggedIn, credential },
      signal,
    });
  }

  public oauthRequest(handle: string) {
    return this.http.get<OAuthRequestMeta>({
      url: baseRoute("/mcp/oauth/request", { request: handle }),
    });
  }

  public oauthConsent(handle: string, consentNonce: string) {
    return this.http.post<{ request: string; consentNonce: string }, OAuthRedirectResponse>({
      url: baseRoute("/mcp/oauth/consent"),
      body: { request: handle, consentNonce },
    });
  }

  public oauthDeny(handle: string) {
    return this.http.post<{ request: string }, OAuthRedirectResponse>({
      url: baseRoute("/mcp/oauth/deny"),
      body: { request: handle },
    });
  }

  public register(body: UserRegistration) {
    return this.http.post<UserRegistration, TokenResponse>({ url: route("/users/register"), body });
  }

  public forgotPassword(email: string) {
    return this.http.post<ForgotPasswordRequest, void>({
      url: route("/users/forgot-password"),
      body: { email },
    });
  }

  public resetPassword(token: string, password: string) {
    return this.http.post<ResetPasswordRequest, void>({
      url: route("/users/reset-password"),
      body: { token, password },
    });
  }
}
