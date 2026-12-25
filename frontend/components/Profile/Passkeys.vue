<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import MdiDelete from "~icons/mdi/delete";
  import MdiFingerprint from "~icons/mdi/fingerprint";
  import MdiLoading from "~icons/mdi/loading";
  import { Button } from "@/components/ui/button";
  import { Badge } from "@/components/ui/badge";
  import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import FormTextField from "~/components/Form/TextField.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import DateTime from "@/components/global/DateTime.vue";
  import { createPasskeyCredential, isPasskeyCancelled, isWebAuthnSupported } from "~/lib/webauthn";
  import type { PasskeyOut } from "~~/lib/api/classes/users";
  import type { PasskeyStatus } from "~~/lib/api/public";

  const { t } = useI18n();
  const api = useUserApi();
  const publicApi = usePublicApi();
  const confirm = useConfirm();
  const { openDialog, closeDialog } = useDialog();

  const status = ref<PasskeyStatus | null>(null);
  const isDemo = ref(false);
  const passkeys = ref<PasskeyOut[]>([]);
  const loading = ref(false);
  const webAuthnSupported = ref(false);

  const showCard = computed(() => Boolean(status.value?.initialized || passkeys.value.length > 0));
  const canAddPasskey = computed(() =>
    Boolean(status.value?.enabled && status.value?.initialized && !isDemo.value && webAuthnSupported.value)
  );

  async function load() {
    loading.value = true;
    const [statusRes, listRes] = await Promise.all([publicApi.status(), api.user.listPasskeys()]);
    loading.value = false;

    if (!statusRes.error && statusRes.data) {
      status.value = statusRes.data.passkeys ?? null;
      isDemo.value = Boolean(statusRes.data.demo);
    }

    if (listRes.error) {
      if (status.value?.initialized) {
        toast.error(t("profile.passkeys.toast.failed_load"));
      }
      return;
    }
    passkeys.value = listRes.data ?? [];
  }

  onMounted(() => {
    webAuthnSupported.value = isWebAuthnSupported();
    void load();
  });

  const form = reactive({
    name: "",
    submitting: false,
  });

  function openCreate() {
    form.name = "";
    form.submitting = false;
    openDialog(DialogID.CreatePasskey);
  }

  async function submitCreate() {
    if (!canAddPasskey.value || form.submitting) return;
    form.submitting = true;
    try {
      const beginRes = await api.user.passkeyRegisterBegin();
      if (beginRes.error || !beginRes.data) {
        toast.error(t("profile.passkeys.toast.failed_create"));
        return;
      }

      const credential = await createPasskeyCredential(beginRes.data.options);
      const label = form.name.trim() || t("profile.passkeys.default_name");
      const finishRes = await api.user.passkeyRegisterFinish(beginRes.data.challengeId, label, credential);
      if (finishRes.error) {
        toast.error(t("profile.passkeys.toast.failed_create"));
        return;
      }

      closeDialog(DialogID.CreatePasskey);
      toast.success(t("profile.passkeys.toast.created"));
      await load();
    } catch (err) {
      if (!isPasskeyCancelled(err)) {
        toast.error(t("profile.passkeys.toast.failed_create"));
      }
    } finally {
      form.submitting = false;
    }
  }

  async function remove(pk: PasskeyOut) {
    const result = await confirm.open(t("profile.passkeys.delete_confirm"));
    if (result.isCanceled) return;

    const { error, response } = await api.user.deletePasskey(pk.id);
    if (error) {
      if (response?.status === 409) {
        toast.error(t("profile.passkeys.toast.last_method"));
      } else {
        toast.error(t("profile.passkeys.toast.failed_delete"));
      }
      return;
    }

    toast.success(t("profile.passkeys.toast.deleted"));
    await load();
  }
</script>

<template>
  <div v-if="showCard">
    <Dialog :dialog-id="DialogID.CreatePasskey">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{ $t("profile.passkeys.create") }}</DialogTitle>
        </DialogHeader>

        <form class="flex flex-col gap-3" @submit.prevent="submitCreate">
          <FormTextField
            v-model="form.name"
            :label="$t('profile.passkeys.name')"
            :placeholder="$t('profile.passkeys.name_placeholder')"
            :max-length="255"
            data-testid="passkey-name-input"
          />

          <DialogFooter>
            <Button
              v-write-guard
              :disabled="form.submitting || !canAddPasskey"
              type="submit"
              data-testid="passkey-submit-button"
            >
              <MdiLoading v-if="form.submitting" class="animate-spin" />
              {{ $t("profile.passkeys.create") }}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>

    <BaseCard plain-title>
      <template #title>
        <BaseSectionHeader>
          <MdiFingerprint class="-mt-1 mr-2" aria-hidden="true" />
          <span>{{ $t("profile.passkeys.title") }}</span>
          <template #description>{{ $t("profile.passkeys.sub") }}</template>
        </BaseSectionHeader>
      </template>

      <div class="px-4 pb-4">
        <div class="mx-1 divide-y rounded-md border">
          <p v-if="!loading && passkeys.length === 0" class="p-2 text-center text-sm">
            {{ $t("profile.passkeys.none") }}
          </p>
          <article v-for="pk in passkeys" :key="pk.id" class="p-2" data-testid="passkey-row">
            <div class="flex flex-wrap items-center gap-2">
              <p class="mr-auto flex items-center gap-2 text-lg">
                <span>{{ pk.name }}</span>
                <Badge v-if="pk.backupState" variant="secondary">{{ $t("profile.passkeys.synced") }}</Badge>
                <Badge v-if="pk.cloneWarning" variant="destructive">{{ $t("profile.passkeys.clone_warning") }}</Badge>
              </p>
              <Button
                v-if="!isDemo"
                v-write-guard
                variant="destructive"
                size="icon"
                :aria-label="$t('global.delete')"
                data-testid="passkey-delete-button"
                @click="remove(pk)"
              >
                <MdiDelete />
              </Button>
            </div>
            <div class="flex flex-wrap justify-between gap-x-4 gap-y-1 py-1 text-sm text-muted-foreground">
              <p>
                {{ $t("profile.passkeys.created") }}:
                <DateTime format="relative" datetime-type="time" :date="pk.createdAt" />
              </p>
              <p>
                {{ $t("profile.passkeys.last_used") }}:
                <template v-if="pk.lastUsedAt">
                  <DateTime format="relative" datetime-type="time" :date="pk.lastUsedAt" />
                </template>
                <template v-else>{{ $t("profile.api_key_never_used") }}</template>
              </p>
            </div>
          </article>
        </div>

        <p v-if="status && !status.enabled" class="mt-3 text-sm text-muted-foreground">
          {{ $t("profile.passkeys.disabled_local_login") }}
        </p>
        <p v-else-if="!webAuthnSupported" class="mt-3 text-sm text-muted-foreground">
          {{ $t("profile.passkeys.unsupported") }}
        </p>

        <div class="mt-4">
          <Button
            v-write-guard
            variant="secondary"
            size="sm"
            :disabled="!canAddPasskey"
            data-testid="add-passkey-button"
            @click="openCreate"
          >
            {{ $t("profile.passkeys.create") }}
          </Button>
        </div>
      </div>
    </BaseCard>
  </div>
</template>
