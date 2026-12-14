<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import BaseContainer from "@/components/Base/Container.vue";
  import AdminNav from "@/components/Admin/Nav.vue";
  import { Button } from "@/components/ui/button";
  import { Badge } from "@/components/ui/badge";
  import { Card } from "@/components/ui/card";
  import { Checkbox } from "@/components/ui/checkbox";
  import { Label } from "@/components/ui/label";
  import { Textarea } from "@/components/ui/textarea";
  import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import FormTextField from "~/components/Form/TextField.vue";
  import { toast } from "@/components/ui/sonner";
  import MdiPlus from "~icons/mdi/plus";
  import MdiPencil from "~icons/mdi/pencil";
  import MdiDelete from "~icons/mdi/delete";
  import MdiLock from "~icons/mdi/lock";
  import type { PermissionsDefinition, RoleOut } from "~~/lib/api/types/data-contracts";
  import { Permission, usePermissionLabel, usePermissions, useRoleLabel } from "~/composables/use-permissions";
  import { apiErrorMessage } from "~/lib/api/errors";

  definePageMeta({
    middleware: ["auth", "admin"],
  });

  const { t } = useI18n();
  useHead({ title: `HomeBox | ${t("admin.tabs.roles")}` });

  const api = useUserApi();
  const confirm = useConfirm();
  const { openDialog, closeDialog } = useDialog();
  const { hasGlobal, refresh: refreshPermissions } = usePermissions();
  const roleLabel = useRoleLabel();
  const permLabel = usePermissionLabel();

  const canManage = computed(() => hasGlobal(Permission.RolesManage));

  const loading = ref(true);
  const saving = ref(false);
  const roles = ref<RoleOut[]>([]);
  const catalogue = ref<PermissionsDefinition[]>([]);

  const editing = ref<RoleOut | null>(null);
  const form = reactive({ name: "", description: "", permissions: [] as string[] });

  /** Permissions grouped for display: scope first, then the catalogue's group. */
  const groupedCatalogue = computed(() => {
    const groups: { scope: string; group: string; items: PermissionsDefinition[] }[] = [];
    for (const def of catalogue.value) {
      let g = groups.find(x => x.scope === def.scope && x.group === def.group);
      if (!g) {
        g = { scope: def.scope, group: def.group, items: [] };
        groups.push(g);
      }
      g.items.push(def);
    }
    return groups;
  });

  const isAdminRole = computed(() => editing.value?.key === "admin");

  const load = async () => {
    loading.value = true;
    try {
      const [r, p] = await Promise.all([api.admin.roles(), api.admin.permissions()]);
      if (r.error) toast.error(apiErrorMessage(t, r));
      roles.value = r.data ?? [];
      catalogue.value = p.error ? [] : (p.data ?? []);
    } finally {
      loading.value = false;
    }
  };

  const openEditor = (role: RoleOut | null) => {
    editing.value = role;
    form.name = role ? role.name : "";
    form.description = role ? role.description : "";
    form.permissions = role ? [...role.permissions] : [];
    openDialog(DialogID.AdminRole);
  };

  const toggle = (key: string, on: boolean | "indeterminate") => {
    const set = new Set(form.permissions);
    if (on === true) set.add(key);
    else set.delete(key);
    form.permissions = [...set];
  };

  const toggleGroup = (items: PermissionsDefinition[], on: boolean) => {
    const set = new Set(form.permissions);
    for (const it of items) {
      if (!hasGlobal(it.key)) continue;
      if (on) set.add(it.key);
      else set.delete(it.key);
    }
    form.permissions = [...set];
  };

  const save = async () => {
    saving.value = true;
    try {
      const body = { name: form.name.trim(), description: form.description.trim(), permissions: form.permissions };
      const res = editing.value ? await api.admin.updateRole(editing.value.id, body) : await api.admin.createRole(body);
      if (res.error) {
        toast.error(apiErrorMessage(t, res));
        return;
      }
      toast.success(t(editing.value ? "admin.roles.updated" : "admin.roles.created"));
      closeDialog(DialogID.AdminRole);
      await Promise.all([load(), refreshPermissions()]);
    } finally {
      saving.value = false;
    }
  };

  const remove = async (role: RoleOut) => {
    const result = await confirm.open(t("admin.roles.delete_confirm", { name: roleLabel(role.key, role.name) }));
    if (result.isCanceled) return;
    const res = await api.admin.deleteRole(role.id);
    if (res.error) {
      toast.error(apiErrorMessage(t, res));
      return;
    }
    toast.success(t("admin.roles.deleted"));
    await load();
  };

  onMounted(load);
</script>

<template>
  <BaseContainer>
    <AdminNav />

    <Teleport to="#admin-header-actions" defer>
      <Button v-if="canManage" size="sm" @click="openEditor(null)">
        <MdiPlus class="mr-1 size-4" />
        {{ $t("admin.roles.create") }}
      </Button>
    </Teleport>

    <div v-if="loading" class="rounded-md border bg-card p-4 text-sm text-muted-foreground">
      {{ $t("global.loading") }}
    </div>

    <div v-else class="grid gap-3 md:grid-cols-2">
      <Card v-for="role in roles" :key="role.id" class="flex flex-col gap-2 p-4">
        <div class="flex items-start justify-between gap-2">
          <div>
            <h2 class="flex items-center gap-2 text-lg font-semibold">
              {{ roleLabel(role.key, role.name) }}
              <Badge v-if="role.isSystem" variant="outline">
                <MdiLock class="mr-1 size-3" />
                {{ $t("admin.roles.system_badge") }}
              </Badge>
            </h2>
            <p class="text-sm text-muted-foreground">
              {{ role.isSystem && role.key ? $t(`admin.roles.system_description.${role.key}`) : role.description }}
            </p>
          </div>
          <div v-if="canManage" class="flex gap-1">
            <Button variant="ghost" size="icon" :aria-label="$t('global.edit')" @click="openEditor(role)">
              <MdiPencil class="size-4" />
            </Button>
            <Button
              v-if="!role.isSystem"
              variant="ghost"
              size="icon"
              :aria-label="$t('global.delete')"
              @click="remove(role)"
            >
              <MdiDelete class="size-4" />
            </Button>
          </div>
        </div>
        <p class="text-xs text-muted-foreground">
          {{ $t("admin.roles.user_count", { count: role.userCount }, role.userCount) }} ·
          {{ $t("admin.roles.permission_count", { count: role.permissions.length }, role.permissions.length) }}
        </p>
        <div class="flex flex-wrap gap-1">
          <Badge v-for="p in role.permissions" :key="p" variant="secondary" class="font-normal" :title="p">
            {{ permLabel.label(p) }}
          </Badge>
        </div>
      </Card>
    </div>

    <Dialog :dialog-id="DialogID.AdminRole">
      <DialogContent class="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{{ editing ? $t("admin.roles.edit") : $t("admin.roles.create") }}</DialogTitle>
        </DialogHeader>

        <form class="flex flex-col gap-4" @submit.prevent="save">
          <FormTextField v-model="form.name" :label="$t('global.name')" :required="true" :max-length="100" />
          <div class="flex flex-col gap-1.5">
            <Label for="role-description">{{ $t("admin.roles.description") }}</Label>
            <Textarea id="role-description" v-model="form.description" :maxlength="1000" rows="2" />
          </div>

          <p v-if="isAdminRole" class="rounded-md bg-secondary p-3 text-sm text-secondary-foreground">
            {{ $t("admin.roles.admin_locked") }}
          </p>

          <div v-else class="flex flex-col gap-4">
            <p class="text-xs text-muted-foreground">{{ $t("admin.roles.escalation_hint") }}</p>
            <fieldset v-for="g in groupedCatalogue" :key="g.scope + g.group" class="rounded-md border p-3">
              <legend class="flex items-center gap-2 px-1 text-sm font-semibold">
                {{ $t(`admin.permission_groups.${g.group}`) }}
                <Badge variant="outline" class="font-normal">{{ $t(`admin.scopes.${g.scope}`) }}</Badge>
              </legend>
              <div class="mb-2 flex gap-2 text-xs">
                <button type="button" class="underline" @click="toggleGroup(g.items, true)">
                  {{ $t("admin.roles.select_all") }}
                </button>
                <button type="button" class="underline" @click="toggleGroup(g.items, false)">
                  {{ $t("admin.roles.select_none") }}
                </button>
              </div>
              <div class="grid gap-2 sm:grid-cols-2">
                <label
                  v-for="def in g.items"
                  :key="def.key"
                  class="flex cursor-pointer items-start gap-2"
                  :class="{ 'cursor-not-allowed opacity-50': !hasGlobal(def.key) }"
                >
                  <Checkbox
                    :model-value="form.permissions.includes(def.key)"
                    :disabled="!hasGlobal(def.key)"
                    class="mt-0.5"
                    @update:model-value="v => toggle(def.key, v)"
                  />
                  <span class="flex flex-col">
                    <span class="text-sm">{{ permLabel.label(def.key) }}</span>
                    <span class="text-xs text-muted-foreground">{{ permLabel.description(def.key) }}</span>
                  </span>
                </label>
              </div>
            </fieldset>
          </div>

          <DialogFooter>
            <Button type="submit" :disabled="saving || !form.name.trim()">
              {{ $t("global.save") }}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  </BaseContainer>
</template>
