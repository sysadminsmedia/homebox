<template>
  <BaseModal :dialog-id="DialogID.CreateGroupInvite" :title="$t('collection.create_invite')" :hide-footer="true">
    <form class="flex min-w-0 flex-col gap-4" @submit.prevent="create">
      <FormTextField v-model="form.uses" :label="$t('collection.uses')" type="number" :required="true" />

      <div class="flex w-full flex-col gap-1.5">
        <Label>{{ $t("collection.members.role") }}</Label>
        <Select v-model="form.roleId">
          <SelectTrigger :aria-label="$t('collection.members.role')">
            <SelectValue :placeholder="$t('collection.grants.select_role')" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="r in grantableRoles" :key="r.id" :value="r.id">
              {{ roleLabel(r.key, r.name) }}
            </SelectItem>
          </SelectContent>
        </Select>
        <p class="text-xs text-muted-foreground">{{ $t("collection.invite_role_hint") }}</p>
      </div>

      <div class="flex w-full flex-col gap-1.5">
        <Label class="cursor-pointer">{{ $t("collection.expires_at") }}</Label>
        <VueDatePicker
          v-model="form.expiresAt"
          :enable-time-picker="true"
          clearable
          :dark="isDark"
          :format="formatDateTime"
        />
      </div>

      <div class="mt-4 flex flex-row-reverse">
        <ButtonGroup>
          <Button :disabled="loading" type="submit">
            {{ $t("global.create") }}
          </Button>
        </ButtonGroup>
      </div>
    </form>
  </BaseModal>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import VueDatePicker from "@vuepic/vue-datepicker";
  import "@vuepic/vue-datepicker/dist/main.css";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import { useDialog } from "~/components/ui/dialog-provider";
  import BaseModal from "@/components/App/CreateModal.vue";
  import FormTextField from "~/components/Form/TextField.vue";
  import { Button, ButtonGroup } from "~/components/ui/button";
  import { Label } from "~/components/ui/label";
  import { toast } from "@/components/ui/sonner";
  import { useUserApi } from "~/composables/use-api";
  import { darkThemes } from "~/lib/data/themes";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "~/components/ui/select";
  import type { RoleOut } from "~~/lib/api/types/data-contracts";
  import { isCollectionPermission, usePermissions, useRoleLabel, type Permission } from "~/composables/use-permissions";
  import { apiErrorMessage } from "~/lib/api/errors";

  const { t } = useI18n();
  const { activeDialog, closeDialog } = useDialog();
  const api = useUserApi();

  const loading = ref(false);
  const form = reactive<{ uses: number; expiresAt: Date | null; roleId: string }>({
    uses: 1,
    expiresAt: defaultExpiry(),
    roleId: "",
  });

  const { can } = usePermissions();
  const roleLabel = useRoleLabel();
  const roles = ref<RoleOut[]>([]);
  // Only roles whose collection permissions the inviter holds can be handed out.
  const grantableRoles = computed(() =>
    roles.value.filter(r => r.permissions.filter(isCollectionPermission).every(p => can(p as Permission)))
  );

  async function loadRoles() {
    const res = await api.admin.roles();
    roles.value = res.error ? [] : (res.data ?? []);
    const preferred = grantableRoles.value.find(r => r.key === "user") ?? grantableRoles.value[0];
    form.roleId = preferred?.id ?? "";
  }

  const isDark = useIsThemeInList(darkThemes);

  const formatDateTime = (date: Date | string | number) => fmtDate(date, "human", "datetime");

  function defaultExpiry(): Date {
    return new Date(Date.now() + 7 * 24 * 60 * 60 * 1000);
  }

  watch(
    () => activeDialog.value,
    active => {
      if (active && active === DialogID.CreateGroupInvite) {
        form.uses = 1;
        form.expiresAt = defaultExpiry();
        loading.value = false;
        void loadRoles();
      }
    }
  );

  async function create() {
    if (loading.value) {
      return;
    }

    const parsedUses = Number(form.uses ?? 0);
    if (!Number.isFinite(parsedUses) || parsedUses < 1 || parsedUses > 100) {
      toast.error(t("components.collection.invite_create_modal.toast.invalid_uses"));
      return;
    }
    const uses = parsedUses;

    if (!form.expiresAt) {
      toast.error(t("components.collection.invite_create_modal.toast.invalid_expiry_missing"));
      return;
    }

    const now = new Date();
    const exp = new Date(form.expiresAt);
    if (exp.getTime() <= now.getTime()) {
      toast.error(t("components.collection.invite_create_modal.toast.invalid_expiry_past"));
      return;
    }

    const expiresAtToSend: Date = exp;

    loading.value = true;

    try {
      const res = await api.group.createInvitation({
        expiresAt: expiresAtToSend,
        uses,
        roleId: form.roleId || undefined,
      });

      if (res.error) {
        toast.error(apiErrorMessage(t, res));
        loading.value = false;
        return;
      }

      const data = res.data ?? undefined;
      closeDialog(DialogID.CreateGroupInvite, data);
    } catch (e) {
      const msg = (e as Error).message ?? String(e);
      toast.error(msg);
    } finally {
      loading.value = false;
    }
  }
</script>
