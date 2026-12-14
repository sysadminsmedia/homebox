import { PermissionsPermission as P } from "~~/lib/api/types/data-contracts";

/**
 * Keeps users without any administrative permission out of /admin. This is
 * only a convenience: every admin endpoint is authorised by the server.
 */
export default defineNuxtRouteMiddleware(() => {
  const ctx = useAuthContext();
  const perms = new Set(ctx.user?.permissions ?? []);
  if (![P.UsersView, P.UsersManage, P.RolesManage].some(p => perms.has(p))) {
    return navigateTo("/home");
  }
});
