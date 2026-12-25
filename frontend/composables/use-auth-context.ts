import type { CookieRef } from "nuxt/app";
import { apiLog } from "~~/lib/diagnostics/api-log";
import type { PublicApi } from "~~/lib/api/public";
import type { UserOut } from "~~/lib/api/types/data-contracts";
import type { UserClient } from "~~/lib/api/user";
import { endOfflineSession, startOfflineSession } from "./use-connectivity";
import type { SerializedAuthenticationCredential } from "~~/lib/webauthn";

export interface IAuthContext {
  get token(): boolean | null;
  get attachmentToken(): string | null;

  /**
   * The current user object for the session. This is undefined if the session is not authorized.
   */
  user?: UserOut;

  /**
   * Returns true if the session is authorized.
   */
  isAuthorized(): boolean;

  /**
   * Invalidates the session by removing the token and the expiresAt. Resolves
   * once the cached data is gone too.
   */
  invalidateSession(): Promise<void>;

  /**
   * Logs out the user and calls the invalidateSession method.
   */
  logout(api: UserClient): ReturnType<UserClient["user"]["logout"]>;

  /**
   * Logs in the user and sets the authorization context via cookies
   */
  login(api: PublicApi, email: string, password: string, stayLoggedIn: boolean): ReturnType<PublicApi["login"]>;

  /**
   * Signs in using a WebAuthn passkey assertion.
   */
  loginWithPasskey(
    api: PublicApi,
    challengeId: string,
    credential: SerializedAuthenticationCredential,
    stayLoggedIn: boolean,
    signal?: AbortSignal
  ): ReturnType<PublicApi["passkeyLoginFinish"]>;
}

class AuthContext implements IAuthContext {
  private static _instance?: AuthContext;

  private static readonly cookieTokenKey = "hb.auth.session";
  private static readonly cookieAttachmentTokenKey = "hb.auth.attachment_token";

  user?: UserOut;
  private _token: CookieRef<string | null>;
  private _attachmentToken: CookieRef<string | null>;

  get token() {
    // @ts-expect-error sometimes it's a boolean I guess?
    return this._token.value === "true" || this._token.value === true;
  }

  get attachmentToken() {
    return this._attachmentToken.value;
  }

  private constructor(token: string, attachmentToken: string) {
    this._token = useCookie(token);
    this._attachmentToken = useCookie(attachmentToken);
  }

  static get instance() {
    if (!this._instance) {
      this._instance = new AuthContext(AuthContext.cookieTokenKey, AuthContext.cookieAttachmentTokenKey);
    }

    return this._instance;
  }

  isExpired() {
    return !this.token;
  }

  isAuthorized() {
    console.debug("isAuthorized", this.token);
    return this.token;
  }

  invalidateSession() {
    this.user = undefined;

    // Delete the cookies at the app base path.
    const path = useAppBase();
    this._token = useCookie(AuthContext.cookieTokenKey, { path });
    this._attachmentToken = useCookie(AuthContext.cookieAttachmentTokenKey, { path });
    this._token.value = null;
    this._attachmentToken.value = null;
    // Nobody else using this device may read what was cached.
    const cleared = endOfflineSession();
    console.log("Session invalidated");
    return cleared;
  }

  private refreshCookiesFromServer() {
    // Re-read cookies written by the backend with the exact AppBase path,
    // Secure, HttpOnly, and SameSite flags instead of rewriting root-path copies.
    const path = useAppBase();
    this._token = useCookie(AuthContext.cookieTokenKey, { path });
    this._attachmentToken = useCookie(AuthContext.cookieAttachmentTokenKey, { path });
  }

  async login(api: PublicApi, email: string, password: string, stayLoggedIn: boolean) {
    const r = await api.login(email, password, stayLoggedIn);

    if (!r.error) {
      this.refreshCookiesFromServer();
      startOfflineSession();
    }

    return r;
  }

  async loginWithPasskey(
    api: PublicApi,
    challengeId: string,
    credential: SerializedAuthenticationCredential,
    stayLoggedIn: boolean,
    signal?: AbortSignal
  ) {
    const r = await api.passkeyLoginFinish(challengeId, credential, stayLoggedIn, signal);

    if (!r.error) {
      this.refreshCookiesFromServer();
      startOfflineSession();
    }

    return r;
  }

  async logout(api: UserClient) {
    const r = await api.user.logout();

    if (!r.error) {
      await this.invalidateSession();
      // The next person to sign in here should not see this session's requests. An expired
      // session keeps them: they explain why it ended.
      apiLog.clear();
    }

    return r;
  }
}

export function useAuthContext(): IAuthContext {
  return AuthContext.instance;
}
