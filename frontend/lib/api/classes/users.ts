import { BaseAPI, route } from "../base";
import type { PasskeyChallengeResponse } from "../public";
import type { SerializedRegistrationCredential } from "../../webauthn";
import type {
  APIKeyCreate,
  APIKeyCreatedOut,
  APIKeyOut,
  ChangePassword,
  FederatedCredentialCreate,
  FederatedCredentialOut,
  UserOut,
  WorkloadIdentityConfigOut,
} from "../types/data-contracts";
import type { Result } from "../types/non-generated";

export type PasskeyOut = {
  id: string;
  userId: string;
  name: string;
  backupEligible: boolean;
  backupState: boolean;
  cloneWarning: boolean;
  attachment: string;
  createdAt: string;
  lastUsedAt: string | null;
};

/** Response from starting an SSO link: the provider URL to navigate to. */
export type OIDCLinkStartOut = { authUrl: string };

/** The current user, including whether the account has a password (needed to
 * link or unlink an SSO identity). */
export type UserSelf = UserOut & { hasPassword?: boolean };

export class UserApi extends BaseAPI {
  public self() {
    return this.http.get<Result<UserSelf>>({ url: route("/users/self") });
  }

  /** Confirms the current password and starts linking an SSO identity. The
   * browser must then navigate to the returned authUrl. */
  public startOidcLink(password: string) {
    return this.http.post<{ password: string }, OIDCLinkStartOut>({
      url: route("/users/self/oidc/link"),
      body: { password },
    });
  }

  /** Confirms the current password and removes the linked SSO identity. */
  public unlinkOidc(password: string) {
    return this.http.post<{ password: string }, void>({
      url: route("/users/self/oidc/unlink"),
      body: { password },
    });
  }

  public logout() {
    return this.http.post<object, void>({ url: route("/users/logout") });
  }

  /** Revokes every session token for the current user across all devices,
   * including this one. Use to invalidate a session that may have been leaked. */
  public logoutAll() {
    return this.http.post<object, void>({ url: route("/users/logout/all") });
  }

  public delete() {
    return this.http.delete<void>({ url: route("/users/self") });
  }

  public changePassword(current: string, newPassword: string) {
    return this.http.put<ChangePassword, void>({
      url: route("/users/self/change-password"),
      body: {
        current,
        new: newPassword,
      },
    });
  }

  public getSettings() {
    return this.http.get<Result<Record<string, unknown>>>({
      url: route("/users/self/settings"),
    });
  }

  public setSettings(settings: Record<string, unknown>) {
    return this.http.put<Record<string, unknown>, Result<Record<string, unknown>>>({
      url: route("/users/self/settings"),
      body: settings,
    });
  }

  public listApiKeys() {
    return this.http.get<APIKeyOut[]>({ url: route("/users/self/api-keys") });
  }

  public createApiKey(body: APIKeyCreate) {
    return this.http.post<APIKeyCreate, APIKeyCreatedOut>({
      url: route("/users/self/api-keys"),
      body,
    });
  }

  public deleteApiKey(id: string) {
    return this.http.delete<void>({ url: route(`/users/self/api-keys/${id}`) });
  }

  /** Whether workload identity federation is enabled, and which issuers a
   * federated credential may trust. */
  public workloadIdentityConfig() {
    return this.http.get<WorkloadIdentityConfigOut>({ url: route("/users/self/federated-credentials/config") });
  }

  public listFederatedCredentials() {
    return this.http.get<FederatedCredentialOut[]>({ url: route("/users/self/federated-credentials") });
  }

  public createFederatedCredential(body: FederatedCredentialCreate) {
    return this.http.post<FederatedCredentialCreate, FederatedCredentialOut>({
      url: route("/users/self/federated-credentials"),
      body,
    });
  }

  public deleteFederatedCredential(id: string) {
    return this.http.delete<void>({ url: route(`/users/self/federated-credentials/${id}`) });
  }

  public listPasskeys() {
    return this.http.get<PasskeyOut[]>({ url: route("/users/self/passkeys") });
  }

  public passkeyRegisterBegin() {
    return this.http.post<object, PasskeyChallengeResponse>({
      url: route("/users/self/passkeys/register/begin"),
      body: {},
    });
  }

  public passkeyRegisterFinish(challengeId: string, name: string, credential: SerializedRegistrationCredential) {
    return this.http.post<
      { challengeId: string; name: string; credential: SerializedRegistrationCredential },
      PasskeyOut
    >({
      url: route("/users/self/passkeys/register/finish"),
      body: { challengeId, name, credential },
    });
  }

  public deletePasskey(id: string) {
    return this.http.delete<void>({ url: route(`/users/self/passkeys/${id}`) });
  }
}
