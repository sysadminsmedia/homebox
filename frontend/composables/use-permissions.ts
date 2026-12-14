import { computed, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { PermissionsPermission as P } from "~~/lib/api/types/data-contracts";

export { PermissionsPermission as Permission } from "~~/lib/api/types/data-contracts";

/**
 * Permissions of the signed-in user, for showing or hiding UI.
 *
 * The server authorises every request on its own; these values only keep the
 * UI from offering actions the user cannot perform. Global permissions come
 * from /users/self, collection permissions from GET /groups for the selected
 * collection (both resolved server-side from roles, memberships and grants).
 */

const globalPerms = ref<string[] | null>(null);
const collectionPerms = ref<Record<string, string[]>>({});
const inflight: Record<string, Promise<void> | undefined> = {};

async function fetchGlobal() {
  const api = useUserApi();
  const { data, error } = await api.user.self();
  if (!error && data?.item) {
    const auth = useAuthContext();
    auth.user = data.item;
    globalPerms.value = data.item.permissions ?? [];
  }
}

function fetchCollection(id: string): Promise<void> {
  const pending = inflight[id];
  if (pending) {
    return pending;
  }
  const p = (async () => {
    try {
      const api = useUserApi();
      const { data, error } = await api.group.get(id);
      collectionPerms.value = { ...collectionPerms.value, [id]: !error && data ? (data.permissions ?? []) : [] };
    } finally {
      inflight[id] = undefined;
    }
  })();
  inflight[id] = p;
  return p;
}

export function usePermissions() {
  const auth = useAuthContext();
  const { selectedId } = useCollections();

  if (globalPerms.value === null && auth.user?.permissions) {
    globalPerms.value = auth.user.permissions;
  }

  const global = computed(() => new Set(globalPerms.value ?? []));
  const collection = computed(() => new Set(selectedId.value ? (collectionPerms.value[selectedId.value] ?? []) : []));
  const loaded = computed(
    () => globalPerms.value !== null && (!selectedId.value || selectedId.value in collectionPerms.value)
  );

  watch(
    selectedId,
    id => {
      if (id && !(id in collectionPerms.value)) {
        void fetchCollection(id);
      }
    },
    { immediate: true }
  );

  if (globalPerms.value === null) {
    void fetchGlobal();
  }

  /** True when the user holds every one of the global permissions. */
  const hasGlobal = (...ps: P[]) => ps.every(p => global.value.has(p));
  /** True when the user holds every one of the permissions in the selected collection. */
  const can = (...ps: P[]) => ps.every(p => collection.value.has(p));

  /** Re-reads permissions after a change to roles or memberships. */
  const refresh = async () => {
    collectionPerms.value = {};
    await Promise.all([fetchGlobal(), selectedId.value ? fetchCollection(selectedId.value) : Promise.resolve()]);
  };

  const isAdminAreaVisible = computed(
    () => global.value.has(P.UsersView) || global.value.has(P.UsersManage) || global.value.has(P.RolesManage)
  );

  return { can, hasGlobal, refresh, loaded, isAdminAreaVisible, global, collection };
}

/** Clears cached permissions, e.g. on sign-out. */
export function resetPermissions() {
  globalPerms.value = null;
  collectionPerms.value = {};
}

const GLOBAL_PERMISSIONS: string[] = [
  P.UsersView,
  P.UsersManage,
  P.RolesManage,
  P.CollectionsCreate,
  P.CollectionsManageAll,
];

/** True for permissions that apply inside a collection (as opposed to instance-wide ones). */
export function isCollectionPermission(p: string) {
  return !GLOBAL_PERMISSIONS.includes(p);
}

/** Translates the names of the built-in roles; custom roles keep their own name. */
export function useRoleLabel() {
  const { t, te } = useI18n();
  return (key: string | undefined | null, name: string) => {
    const k = `admin.roles.system.${key ?? ""}`;
    return key && te(k) ? t(k) : name;
  };
}

/** Translated label and description of a permission key. */
export function usePermissionLabel() {
  const { t, te } = useI18n();
  return {
    label: (p: string) => (te(`permissions.${p}.label`) ? t(`permissions.${p}.label`) : p),
    description: (p: string) => (te(`permissions.${p}.description`) ? t(`permissions.${p}.description`) : ""),
  };
}
