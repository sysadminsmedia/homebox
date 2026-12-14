import { BaseAPI, route } from "../base";
import type {
  AdminUserInvite,
  AdminUserInviteOut,
  AdminUserOut,
  AdminUserUpdate,
  PermissionsDefinition,
  RoleCreate,
  RoleOut,
  RoleUpdate,
} from "../types/data-contracts";

/**
 * Instance administration: users, roles and the permission catalogue.
 * Every endpoint is authorised server-side by a global permission
 * (users.view / users.manage / roles.manage); the UI only hides what the
 * caller cannot use.
 */
export class AdminApi extends BaseAPI {
  /** The permission catalogue (global and collection scope). */
  permissions() {
    return this.http.get<PermissionsDefinition[]>({ url: route("/admin/permissions") });
  }

  /** All roles; readable by every signed-in user so role pickers work. */
  roles() {
    return this.http.get<RoleOut[]>({ url: route("/roles") });
  }

  createRole(body: RoleCreate) {
    return this.http.post<RoleCreate, RoleOut>({ url: route("/admin/roles"), body });
  }

  updateRole(id: string, body: RoleUpdate) {
    return this.http.put<RoleUpdate, RoleOut>({ url: route(`/admin/roles/${id}`), body });
  }

  deleteRole(id: string) {
    return this.http.delete<void>({ url: route(`/admin/roles/${id}`) });
  }

  users() {
    return this.http.get<AdminUserOut[]>({ url: route("/admin/users") });
  }

  user(id: string) {
    return this.http.get<AdminUserOut>({ url: route(`/admin/users/${id}`) });
  }

  inviteUser(body: Partial<AdminUserInvite> & Pick<AdminUserInvite, "name" | "email">) {
    return this.http.post<typeof body, AdminUserInviteOut>({ url: route("/admin/users"), body });
  }

  /** Only the fields that are present are changed. */
  updateUser(id: string, body: Partial<AdminUserUpdate>) {
    return this.http.put<Partial<AdminUserUpdate>, AdminUserOut>({ url: route(`/admin/users/${id}`), body });
  }

  deleteUser(id: string) {
    return this.http.delete<void>({ url: route(`/admin/users/${id}`) });
  }
}
