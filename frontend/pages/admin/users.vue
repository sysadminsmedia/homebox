<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import BaseContainer from "@/components/Base/Container.vue";
  import AdminNav from "@/components/Admin/Nav.vue";
  import { Button } from "@/components/ui/button";
  import { Badge } from "@/components/ui/badge";
  import { Checkbox } from "@/components/ui/checkbox";
  import { Switch } from "@/components/ui/switch";
  import { Input } from "@/components/ui/input";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
  import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
  } from "@/components/ui/dialog";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import FormTextField from "~/components/Form/TextField.vue";
  import CopyText from "@/components/global/CopyText.vue";
  import { toast } from "@/components/ui/sonner";
  import MdiPlus from "~icons/mdi/plus";
  import MdiPencil from "~icons/mdi/pencil";
  import MdiDelete from "~icons/mdi/delete";
  import MdiClose from "~icons/mdi/close";
  import type { AdminUserInviteOut, AdminUserOut, Group, RoleOut } from "~~/lib/api/types/data-contracts";
  import { Permission, isCollectionPermission, usePermissions, useRoleLabel } from "~/composables/use-permissions";
  import { apiErrorMessage } from "~/lib/api/errors";

  definePageMeta({
    middleware: ["auth", "admin"],
  });

  const { t } = useI18n();
  useHead({ title: `HomeBox | ${t("admin.tabs.users")}` });

  const api = useUserApi();
  const auth = useAuthContext();
  const confirm = useConfirm();
  const { openDialog, closeDialog } = useDialog();
  const { hasGlobal } = usePermissions();
  const roleLabel = useRoleLabel();

  const canManage = computed(() => hasGlobal(Permission.UsersManage));
  const currentUserId = computed(() => auth.user?.id ?? "");

  const loading = ref(true);
  const saving = ref(false);
  const users = ref<AdminUserOut[]>([]);
  const roles = ref<RoleOut[]>([]);
  const collections = ref<Group[]>([]);
  const filter = ref("");

  const editing = ref<AdminUserOut | null>(null);
  const inviteResult = ref<AdminUserInviteOut | null>(null);
  const form = reactive({
    name: "",
    email: "",
    password: "",
    sendEmail: false,
    disabled: false,
    roleIds: [] as string[],
    collections: [] as { collectionId: string; roleId: string }[],
  });

  const isSelf = computed(() => editing.value?.id === currentUserId.value);

  /** Roles the admin can hand out: the server refuses roles with permissions the admin lacks. */
  const assignableRoles = computed(() => roles.value.filter(r => r.permissions.every(p => hasGlobal(p as Permission))));
  /** Roles usable as a collection membership role (only their collection permissions count). */
  const membershipRoles = computed(() =>
    roles.value.filter(r => r.permissions.filter(isCollectionPermission).length > 0)
  );

  const filteredUsers = computed(() => {
    const q = filter.value.trim().toLowerCase();
    if (!q) return users.value;
    return users.value.filter(u => u.name.toLowerCase().includes(q) || u.email.toLowerCase().includes(q));
  });

  const defaultRoleId = computed(() => roles.value.find(r => r.key === "user")?.id ?? "");

  const load = async () => {
    loading.value = true;
    try {
      const [u, r, c] = await Promise.all([api.admin.users(), api.admin.roles(), api.group.getAll()]);
      if (u.error) toast.error(apiErrorMessage(t, u));
      users.value = u.data ?? [];
      roles.value = r.error ? [] : (r.data ?? []);
      collections.value = c.error ? [] : (c.data ?? []);
    } finally {
      loading.value = false;
    }
  };

  const openEditor = (user: AdminUserOut | null) => {
    editing.value = user;
    inviteResult.value = null;
    form.name = user?.name ?? "";
    form.email = user?.email ?? "";
    form.password = "";
    form.sendEmail = false;
    form.disabled = user?.disabled ?? false;
    form.roleIds = user ? user.roles.map(r => r.id) : defaultRoleId.value ? [defaultRoleId.value] : [];
    form.collections = user ? user.collections.map(c => ({ collectionId: c.id, roleId: c.role?.id ?? "" })) : [];
    openDialog(DialogID.AdminUser);
  };

  const toggleRole = (id: string, on: boolean | "indeterminate") => {
    const set = new Set(form.roleIds);
    if (on === true) set.add(id);
    else set.delete(id);
    form.roleIds = [...set];
  };

  const addMembership = () => {
    const free = collections.value.find(c => !form.collections.some(m => m.collectionId === c.id));
    form.collections.push({ collectionId: free?.id ?? "", roleId: defaultRoleId.value });
  };

  const collectionName = (id: string) => collections.value.find(c => c.id === id)?.name ?? id;

  const save = async () => {
    saving.value = true;
    try {
      const memberships = form.collections.filter(m => m.collectionId && m.roleId);
      if (editing.value) {
        const body = isSelf.value
          ? { name: form.name.trim(), email: form.email.trim() }
          : {
              name: form.name.trim(),
              email: form.email.trim(),
              roleIds: form.roleIds,
              collections: memberships,
              disabled: form.disabled,
            };
        const res = await api.admin.updateUser(editing.value.id, body);
        if (res.error) {
          toast.error(apiErrorMessage(t, res));
          return;
        }
        toast.success(t("admin.users.updated"));
        closeDialog(DialogID.AdminUser);
      } else {
        const res = await api.admin.inviteUser({
          name: form.name.trim(),
          email: form.email.trim(),
          password: form.password || undefined,
          roleIds: form.roleIds,
          collections: memberships,
          sendEmail: form.sendEmail,
        });
        if (res.error) {
          toast.error(apiErrorMessage(t, res));
          return;
        }
        inviteResult.value = res.data;
        toast.success(t("admin.users.invited"));
      }
      await load();
    } finally {
      saving.value = false;
    }
  };

  const setDisabled = async (user: AdminUserOut, disabled: boolean) => {
    if (disabled) {
      const result = await confirm.open(t("admin.users.disable_confirm", { name: user.name }));
      if (result.isCanceled) return;
    }
    const res = await api.admin.updateUser(user.id, { disabled });
    if (res.error) {
      toast.error(apiErrorMessage(t, res));
      return;
    }
    toast.success(t(disabled ? "admin.users.disabled_toast" : "admin.users.enabled_toast"));
    await load();
  };

  const remove = async (user: AdminUserOut) => {
    const result = await confirm.open(t("admin.users.delete_confirm", { name: user.name }));
    if (result.isCanceled) return;
    const res = await api.admin.deleteUser(user.id);
    if (res.error) {
      toast.error(apiErrorMessage(t, res));
      return;
    }
    toast.success(t("admin.users.deleted"));
    await load();
  };

  onMounted(load);
</script>

<template>
  <BaseContainer>
    <AdminNav />

    <Teleport to="#admin-header-actions" defer>
      <Input v-model="filter" type="search" class="h-8 w-48" :placeholder="$t('global.search')" />
      <Button v-if="canManage" size="sm" @click="openEditor(null)">
        <MdiPlus class="mr-1 size-4" />
        {{ $t("admin.users.invite") }}
      </Button>
    </Teleport>

    <div v-if="loading" class="rounded-md border bg-card p-4 text-sm text-muted-foreground">
      {{ $t("global.loading") }}
    </div>

    <div v-else class="scroll-bg overflow-x-auto rounded-md border bg-card">
      <Table class="min-w-[760px]">
        <TableHeader>
          <TableRow>
            <TableHead>{{ $t("global.name") }}</TableHead>
            <TableHead>{{ $t("global.email") }}</TableHead>
            <TableHead>{{ $t("admin.users.roles") }}</TableHead>
            <TableHead>{{ $t("admin.users.collections") }}</TableHead>
            <TableHead>{{ $t("admin.users.status") }}</TableHead>
            <TableHead class="w-28 text-right"></TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="user in filteredUsers" :key="user.id" :class="{ 'opacity-60': user.disabled }">
            <TableCell>
              {{ user.name }}
              <Badge v-if="user.id === currentUserId" variant="outline" class="ml-1">{{ $t("admin.users.you") }}</Badge>
            </TableCell>
            <TableCell class="break-all">{{ user.email }}</TableCell>
            <TableCell>
              <div class="flex flex-wrap gap-1">
                <Badge v-for="r in user.roles" :key="r.id" variant="secondary">{{ roleLabel(r.key, r.name) }}</Badge>
              </div>
            </TableCell>
            <TableCell>
              <div class="flex flex-wrap gap-1 text-xs">
                <span v-for="c in user.collections" :key="c.id" class="rounded bg-muted px-1.5 py-0.5">
                  {{ c.name }}: {{ roleLabel(c.role?.key, c.role?.name ?? "") }}
                </span>
              </div>
            </TableCell>
            <TableCell>
              <Switch
                v-if="canManage && user.id !== currentUserId"
                :model-value="!user.disabled"
                :aria-label="$t('admin.users.active')"
                @update:model-value="v => setDisabled(user, !v)"
              />
              <Badge v-else :variant="user.disabled ? 'destructive' : 'outline'">
                {{ user.disabled ? $t("admin.users.disabled") : $t("admin.users.active") }}
              </Badge>
            </TableCell>
            <TableCell>
              <div v-if="canManage" class="flex justify-end gap-1">
                <Button variant="ghost" size="icon" :aria-label="$t('global.edit')" @click="openEditor(user)">
                  <MdiPencil class="size-4" />
                </Button>
                <Button
                  v-if="user.id !== currentUserId"
                  variant="ghost"
                  size="icon"
                  :aria-label="$t('global.delete')"
                  @click="remove(user)"
                >
                  <MdiDelete class="size-4" />
                </Button>
              </div>
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </div>

    <Dialog :dialog-id="DialogID.AdminUser">
      <DialogContent class="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{{ editing ? $t("admin.users.edit") : $t("admin.users.invite") }}</DialogTitle>
          <DialogDescription v-if="!editing && !inviteResult">{{
            $t("admin.users.invite_description")
          }}</DialogDescription>
        </DialogHeader>

        <div v-if="inviteResult" class="flex flex-col gap-3">
          <p class="text-sm">
            {{
              inviteResult.emailSent
                ? $t("admin.users.invite_sent", { email: inviteResult.user.email })
                : $t("admin.users.invite_link_hint")
            }}
          </p>
          <div v-if="inviteResult.inviteUrl" class="flex items-center gap-2 rounded-md bg-muted p-2">
            <code class="grow break-all text-xs">{{ inviteResult.inviteUrl }}</code>
            <CopyText :text="inviteResult.inviteUrl" :icon-size="16" />
          </div>
          <p class="text-xs text-muted-foreground">
            {{ $t("admin.users.invite_expires", { date: new Date(inviteResult.expiresAt).toLocaleString() }) }}
          </p>
          <DialogFooter>
            <Button @click="closeDialog(DialogID.AdminUser)">{{ $t("global.close") }}</Button>
          </DialogFooter>
        </div>

        <form v-else class="flex flex-col gap-4" @submit.prevent="save">
          <FormTextField v-model="form.name" :label="$t('global.name')" :required="true" :max-length="255" />
          <FormTextField v-model="form.email" :label="$t('global.email')" type="email" :required="true" />

          <template v-if="!editing">
            <FormTextField
              v-model="form.password"
              :label="$t('admin.users.initial_password')"
              type="password"
              autocomplete="new-password"
            />
            <p class="-mt-3 text-xs text-muted-foreground">{{ $t("admin.users.initial_password_hint") }}</p>
            <label class="flex items-center gap-2 text-sm">
              <Switch v-model="form.sendEmail" />
              {{ $t("admin.users.send_email") }}
            </label>
          </template>

          <p v-if="isSelf" class="rounded-md bg-secondary p-3 text-sm text-secondary-foreground">
            {{ $t("admin.users.self_hint") }}
          </p>

          <template v-else>
            <label v-if="editing" class="flex items-center gap-2 text-sm">
              <Switch :model-value="!form.disabled" @update:model-value="v => (form.disabled = !v)" />
              {{ $t("admin.users.active") }}
            </label>

            <fieldset class="rounded-md border p-3">
              <legend class="px-1 text-sm font-semibold">{{ $t("admin.users.global_roles") }}</legend>
              <p class="mb-2 text-xs text-muted-foreground">{{ $t("admin.users.global_roles_hint") }}</p>
              <div class="grid gap-2 sm:grid-cols-2">
                <label
                  v-for="r in roles"
                  :key="r.id"
                  class="flex items-center gap-2 text-sm"
                  :class="{ 'opacity-50': !assignableRoles.some(a => a.id === r.id) }"
                >
                  <Checkbox
                    :model-value="form.roleIds.includes(r.id)"
                    :disabled="!assignableRoles.some(a => a.id === r.id)"
                    @update:model-value="v => toggleRole(r.id, v)"
                  />
                  {{ roleLabel(r.key, r.name) }}
                </label>
              </div>
            </fieldset>

            <fieldset class="rounded-md border p-3">
              <legend class="px-1 text-sm font-semibold">{{ $t("admin.users.collections") }}</legend>
              <p class="mb-2 text-xs text-muted-foreground">{{ $t("admin.users.collections_hint") }}</p>
              <div v-for="(m, i) in form.collections" :key="i" class="mb-2 flex flex-wrap items-center gap-2">
                <Select v-model="m.collectionId">
                  <SelectTrigger class="w-48" :aria-label="$t('menu.collection')">
                    <SelectValue :placeholder="collectionName(m.collectionId)" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="c in collections" :key="c.id" :value="c.id">{{ c.name }}</SelectItem>
                  </SelectContent>
                </Select>
                <Select v-model="m.roleId">
                  <SelectTrigger class="w-44" :aria-label="$t('collection.members.role')">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="r in membershipRoles" :key="r.id" :value="r.id">
                      {{ roleLabel(r.key, r.name) }}
                    </SelectItem>
                  </SelectContent>
                </Select>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  :aria-label="$t('global.remove')"
                  @click="form.collections.splice(i, 1)"
                >
                  <MdiClose class="size-4" />
                </Button>
              </div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                :disabled="form.collections.length >= collections.length"
                @click="addMembership"
              >
                <MdiPlus class="mr-1 size-4" />
                {{ $t("admin.users.add_collection") }}
              </Button>
            </fieldset>
          </template>

          <DialogFooter>
            <Button type="submit" :disabled="saving || !form.name.trim() || !form.email.trim()">
              {{ editing ? $t("global.save") : $t("admin.users.invite") }}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  </BaseContainer>
</template>
