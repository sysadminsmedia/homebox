<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
  import { Button } from "@/components/ui/button";
  import { Badge } from "@/components/ui/badge";
  import { Label } from "@/components/ui/label";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import MdiDelete from "~icons/mdi/delete";
  import MdiPlus from "~icons/mdi/plus";
  import { toast } from "@/components/ui/sonner";
  import type { CollectionMember, CollectionRoleGrant, RoleOut } from "~~/lib/api/types/data-contracts";
  import { Permission, isCollectionPermission, usePermissions, useRoleLabel } from "~/composables/use-permissions";
  import { apiErrorMessage } from "~/lib/api/errors";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();

  useHead({ title: `HomeBox | ${t("collection.tabs.members")}` });

  const api = useUserApi();
  const auth = useAuthContext();
  const confirm = useConfirm();
  const { can, hasGlobal, refresh: refreshPermissions } = usePermissions();

  const loading = ref(true);
  const members = ref<CollectionMember[]>([]);
  const grants = ref<CollectionRoleGrant[]>([]);
  const roles = ref<RoleOut[]>([]);
  const busy = ref<Record<string, boolean>>({});
  const grantRoleId = ref("");

  const currentUserId = computed(() => auth.user?.id ?? "");
  const canManage = computed(() => can(Permission.CollectionMembers));
  const isLastMember = computed(() => members.value.length <= 1);

  /** Roles the user may hand out: the server refuses any role carrying a
   * collection permission the user does not hold here. */
  const grantableRoles = computed(() =>
    roles.value.filter(r => r.permissions.filter(isCollectionPermission).every(p => can(p as Permission)))
  );
  const ungrantedRoles = computed(() => grantableRoles.value.filter(r => !grants.value.some(g => g.role.id === r.id)));
  const roleLabel = useRoleLabel();

  const load = async () => {
    loading.value = true;
    try {
      const [m, g, r] = await Promise.all([api.group.getMembers(), api.group.getRoleGrants(), api.admin.roles()]);
      if (m.error) {
        toast.error(apiErrorMessage(t, m));
      }
      members.value = m.data ?? [];
      grants.value = g.error ? [] : (g.data ?? []);
      roles.value = r.error ? [] : (r.data ?? []);
    } finally {
      loading.value = false;
    }
  };

  const changeRole = async (member: CollectionMember, roleId: string) => {
    if (!roleId || roleId === member.role?.id) return;
    busy.value = { ...busy.value, [member.id]: true };
    try {
      const res = await api.group.updateMember(member.id, { roleId });
      if (res.error) {
        toast.error(apiErrorMessage(t, res));
      } else {
        toast.success(t("collection.members.role_updated"));
        if (member.id === currentUserId.value) {
          await refreshPermissions();
        }
      }
    } finally {
      busy.value = { ...busy.value, [member.id]: false };
      await load();
    }
  };

  const handleRemove = async (user: CollectionMember) => {
    if (!user?.id) return;

    if (isLastMember.value && user.id === currentUserId.value) {
      toast.error(t("collection.members.cannot_remove_last"));
      return;
    }

    const result = await confirm.open(t("collection.members.remove_confirm"));
    if (result.isCanceled) {
      return;
    }

    busy.value = { ...busy.value, [user.id]: true };
    try {
      const res = await api.group.removeMember(user.id);
      if (res.error) {
        toast.error(apiErrorMessage(t, res));
      } else {
        members.value = members.value.filter(m => m.id !== user.id);
        toast.success(t("collection.members.removed"));
      }
    } finally {
      busy.value = { ...busy.value, [user.id]: false };
    }
  };

  const addGrant = async () => {
    if (!grantRoleId.value) return;
    const res = await api.group.addRoleGrant({ roleId: grantRoleId.value });
    if (res.error) {
      toast.error(apiErrorMessage(t, res));
      return;
    }
    grantRoleId.value = "";
    toast.success(t("collection.grants.added"));
    await load();
  };

  const removeGrant = async (grant: CollectionRoleGrant) => {
    const result = await confirm.open(t("collection.grants.remove_confirm", { role: grant.role.name }));
    if (result.isCanceled) return;
    const res = await api.group.deleteRoleGrant(grant.id);
    if (res.error) {
      toast.error(apiErrorMessage(t, res));
      return;
    }
    toast.success(t("collection.grants.removed"));
    await load();
  };

  onMounted(() => {
    load();
  });
</script>

<template>
  <div class="space-y-6">
    <div v-if="loading" class="rounded-md border bg-card p-4 text-sm text-muted-foreground">
      {{ $t("global.loading") }}
    </div>

    <template v-else>
      <div>
        <div v-if="!members.length" class="rounded-md border bg-card p-4 text-sm text-muted-foreground">
          {{ $t("collection.members.empty") }}
        </div>

        <div v-else class="scroll-bg overflow-x-auto rounded-md border bg-card">
          <Table class="min-w-[560px]">
            <TableHeader>
              <TableRow>
                <TableHead>{{ $t("collection.members.name") }}</TableHead>
                <TableHead>{{ $t("collection.members.email") }}</TableHead>
                <TableHead>{{ $t("collection.members.role") }}</TableHead>
                <TableHead class="w-20 text-right"></TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-for="user in members" :key="user.id" :class="{ 'opacity-60': user.disabled }">
                <TableCell>
                  {{ user.name }}
                  <Badge v-if="user.disabled" variant="outline" class="ml-2">{{ $t("admin.users.disabled") }}</Badge>
                </TableCell>
                <TableCell>{{ user.email }}</TableCell>
                <TableCell>
                  <Select
                    v-if="canManage"
                    :model-value="user.role?.id"
                    :disabled="busy[user.id]"
                    @update:model-value="val => changeRole(user, String(val || ''))"
                  >
                    <SelectTrigger class="h-8 w-48" :aria-label="$t('collection.members.role')">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem
                        v-for="r in roles"
                        :key="r.id"
                        :value="r.id"
                        :disabled="!grantableRoles.some(g => g.id === r.id)"
                      >
                        {{ roleLabel(r.key, r.name) }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <Badge v-else variant="secondary">{{ roleLabel(user.role?.key, user.role?.name ?? "") }}</Badge>
                </TableCell>
                <TableCell>
                  <div class="flex justify-end">
                    <TooltipProvider v-if="canManage || user.id === currentUserId" :delay-duration="0">
                      <Tooltip>
                        <TooltipTrigger as-child>
                          <Button
                            variant="destructive"
                            size="icon"
                            :aria-label="$t('global.delete')"
                            :disabled="busy[user.id] || (isLastMember && user.id === currentUserId)"
                            @click="handleRemove(user)"
                          >
                            <MdiDelete class="size-4" />
                          </Button>
                        </TooltipTrigger>
                        <TooltipContent>
                          {{ user.id === currentUserId ? $t("collection.leave_collection") : $t("global.delete") }}
                        </TooltipContent>
                      </Tooltip>
                    </TooltipProvider>
                  </div>
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </div>
      </div>

      <div class="space-y-3 rounded-md border bg-card p-4">
        <div>
          <h2 class="text-lg font-semibold">{{ $t("collection.grants.title") }}</h2>
          <p class="text-sm text-muted-foreground">{{ $t("collection.grants.description") }}</p>
        </div>

        <div v-if="!grants.length" class="text-sm text-muted-foreground">{{ $t("collection.grants.empty") }}</div>
        <ul v-else class="divide-y">
          <li v-for="g in grants" :key="g.id" class="flex items-center justify-between py-2">
            <Badge variant="secondary">{{ roleLabel(g.role.key, g.role.name) }}</Badge>
            <Button
              v-if="canManage"
              variant="ghost"
              size="icon"
              :aria-label="$t('global.delete')"
              @click="removeGrant(g)"
            >
              <MdiDelete class="size-4" />
            </Button>
          </li>
        </ul>

        <form v-if="canManage" class="flex flex-wrap items-end gap-2" @submit.prevent="addGrant">
          <div class="flex flex-col gap-1.5">
            <Label>{{ $t("collection.grants.role") }}</Label>
            <Select v-model="grantRoleId">
              <SelectTrigger class="w-56">
                <SelectValue :placeholder="$t('collection.grants.select_role')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="r in ungrantedRoles" :key="r.id" :value="r.id">
                  {{ roleLabel(r.key, r.name) }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <Button type="submit" size="sm" :disabled="!grantRoleId">
            <MdiPlus class="mr-1 size-4" />
            {{ $t("collection.grants.add") }}
          </Button>
        </form>
        <p v-if="hasGlobal(Permission.CollectionsManageAll)" class="text-xs text-muted-foreground">
          {{ $t("collection.grants.manage_all_hint") }}
        </p>
      </div>
    </template>
  </div>
</template>
