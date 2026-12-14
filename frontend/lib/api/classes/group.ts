import { BaseAPI, route } from "../base";
import type {
  CollectionMember,
  CollectionRoleGrant,
  CurrenciesCurrency,
  Group,
  GroupAcceptInvitationResponse,
  GroupInvitation,
  GroupInvitationCreate,
  GroupMemberAdd,
  GroupMemberUpdate,
  GroupRoleGrantCreate,
  GroupUpdate,
} from "../types/data-contracts";

function tenant(groupId?: string) {
  return groupId ? { "X-Tenant": groupId } : undefined;
}

export class GroupApi extends BaseAPI {
  /**
   * Create a new invitation for the current group.
   */
  createInvitation(data: Omit<GroupInvitationCreate, "roleId"> & { roleId?: string }) {
    return this.http.post<typeof data, GroupInvitation>({
      url: route("/groups/invitations"),
      body: data,
    });
  }

  /**
   * Accept an invitation.
   */
  acceptInvitation(id: string) {
    return this.http.post<null, GroupAcceptInvitationResponse>({
      url: route(`/groups/invitations/${id}`),
    });
  }

  /**
   * Get all invitations for the current group.
   */
  getInvitations() {
    return this.http.get<GroupInvitation[]>({
      url: route("/groups/invitations"),
    });
  }

  /**
   * Delete an invitation by ID.
   */
  deleteInvitation(id: string) {
    return this.http.delete<void>({
      url: route(`/groups/invitations/${id}`),
    });
  }

  /**
   * Get all members of the current (or specified) group.
   */
  getMembers(groupId?: string) {
    const headers = groupId
      ? {
          "X-Tenant": groupId,
        }
      : undefined;
    return this.http.get<CollectionMember[]>({
      url: route(`/groups/members`),
      headers,
    });
  }

  /**
   * Add an existing user to the current (or specified) group with a membership role.
   */
  addMember(data: GroupMemberAdd, groupId?: string) {
    return this.http.post<GroupMemberAdd, void>({
      url: route(`/groups/members`),
      headers: tenant(groupId),
      body: data,
    });
  }

  /**
   * Change a member's role in the current (or specified) group.
   */
  updateMember(userId: string, data: GroupMemberUpdate, groupId?: string) {
    return this.http.put<GroupMemberUpdate, void>({
      url: route(`/groups/members/${userId}`),
      headers: tenant(groupId),
      body: data,
    });
  }

  /**
   * Roles granted to the whole collection: every user holding the role gets
   * the role's collection permissions here.
   */
  getRoleGrants(groupId?: string) {
    return this.http.get<CollectionRoleGrant[]>({
      url: route(`/groups/role-grants`),
      headers: tenant(groupId),
    });
  }

  addRoleGrant(data: GroupRoleGrantCreate, groupId?: string) {
    return this.http.post<GroupRoleGrantCreate, CollectionRoleGrant>({
      url: route(`/groups/role-grants`),
      headers: tenant(groupId),
      body: data,
    });
  }

  deleteRoleGrant(id: string, groupId?: string) {
    return this.http.delete<void>({
      url: route(`/groups/role-grants/${id}`),
      headers: tenant(groupId),
    });
  }

  /**
   * Remove a user from the current (or specified) group.
   */
  removeMember(userId: string, groupId?: string) {
    const headers = groupId
      ? {
          "X-Tenant": groupId,
        }
      : undefined;
    return this.http.delete<void>({
      url: route(`/groups/members/${userId}`),
      headers,
    });
  }

  /**
   * Update group name and currency.
   */
  update(data: GroupUpdate, groupId?: string) {
    const headers = groupId
      ? {
          "X-Tenant": groupId,
        }
      : undefined;
    return this.http.put<GroupUpdate, Group>({
      url: route(`/groups`),
      headers,
      body: data,
    });
  }

  /**
   * Get a group by ID, if no ID is provided, get the current group.
   */
  get(groupId?: string) {
    const headers = groupId
      ? {
          "X-Tenant": groupId,
        }
      : undefined;
    return this.http.get<Group>({
      url: route(`/groups`),
      headers,
    });
  }

  /**
   * Get all groups the user is a member of.
   */
  getAll() {
    return this.http.get<Group[]>({
      url: route("/groups/all"),
    });
  }

  /**
   * Create a new group with the given name.
   */
  create(name: string) {
    return this.http.post<
      {
        name: string;
      },
      Group
    >({
      url: route("/groups"),
      body: { name },
    });
  }

  /**
   * Delete a group by ID, if no ID is provided, delete the current group.
   */
  delete(groupId?: string) {
    const headers = groupId
      ? {
          "X-Tenant": groupId,
        }
      : undefined;
    return this.http.delete<void>({
      url: route(`/groups`),
      headers,
    });
  }

  /**
   * Get all currencies.
   */
  currencies() {
    return this.http.get<CurrenciesCurrency[]>({
      url: route("/currencies"),
    });
  }
}
