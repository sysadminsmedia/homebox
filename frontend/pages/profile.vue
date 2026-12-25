<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import type { Detail } from "~~/components/global/DetailsSection/types";
  import MdiLoading from "~icons/mdi/loading";
  import MdiAccount from "~icons/mdi/account";
  import MdiCellphone from "~icons/mdi/cellphone";
  import MdiDelete from "~icons/mdi/delete";
  import MdiFill from "~icons/mdi/fill";
  import MdiKeyVariant from "~icons/mdi/key-variant";
  import MdiContentCopy from "~icons/mdi/content-copy";
  import MdiShieldAccount from "~icons/mdi/shield-account";
  import { Button } from "@/components/ui/button";
  import { Label } from "@/components/ui/label";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { useDialog } from "@/components/ui/dialog-provider";
  import LanguageSelector from "~/components/App/LanguageSelector.vue";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import ThemePicker from "~/components/App/ThemePicker.vue";
  import ItemDuplicateSettings from "~/components/Item/DuplicateSettings.vue";
  import FormPassword from "~/components/Form/Password.vue";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormCheckbox from "~/components/Form/Checkbox.vue";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import DetailsSection from "@/components/global/DetailsSection/DetailsSection.vue";
  import DateTime from "@/components/global/DateTime.vue";
  import ProfileWorkloadIdentity from "~/components/Profile/WorkloadIdentity.vue";
  import ProfileOfflineData from "~/components/Profile/OfflineData.vue";
  import ProfileProductLookupSettings from "~/components/Profile/ProductLookupSettings.vue";
  import ProfilePasskeys from "~/components/Profile/Passkeys.vue";
  import ProfileListSettings from "~/components/Profile/ListSettings.vue";
  import PasswordScore from "~/components/global/PasswordScore.vue";
  import { apiLog } from "~~/lib/diagnostics/api-log";
  import { PASSWORD_MIN_LENGTH, PASSWORD_RULES } from "~/lib/passwords";
  import type { APIKeyOut } from "~~/lib/api/types/data-contracts";

  const { t } = useI18n();

  definePageMeta({
    middleware: ["auth"],
  });
  useHead({
    title: "HomeBox | " + t("menu.profile"),
  });

  const api = useUserApi();
  const confirm = useConfirm();

  const { openDialog, closeDialog } = useDialog();

  const preferences = useViewPreferences();
  function setDisplayHeader() {
    preferences.value.displayLegacyHeader = !preferences.value.displayLegacyHeader;
  }
  function setLegacyImageFit() {
    preferences.value.legacyImageFit = !preferences.value.legacyImageFit;
  }

  const auth = useAuthContext();

  const details = computed(() => {
    return [
      {
        name: "global.name",
        text: auth.user?.name || t("global.unknown"),
      },
      {
        name: "global.email",
        text: auth.user?.email || t("global.unknown"),
      },
    ] as Detail[];
  });

  async function deleteProfile() {
    const result = await confirm.open(t("profile.delete_account_confirm"));

    if (result.isCanceled) {
      return;
    }

    const { response } = await api.user.delete();

    if (response?.status === 204) {
      toast.success(t("profile.toast.account_deleted"));
      auth.logout(api);
      navigateTo("/");
    }

    toast.error(t("profile.toast.failed_delete_account"));
  }

  const passwordChange = reactive({
    loading: false,
    current: "",
    new: "",
    isValid: false,
  });

  async function changePassword() {
    passwordChange.loading = true;
    if (!passwordChange.isValid) {
      passwordChange.loading = false;
      return;
    }

    const { error } = await api.user.changePassword(passwordChange.current, passwordChange.new);

    if (error) {
      toast.error(t("profile.toast.failed_change_password"));
      passwordChange.loading = false;
      return;
    }

    toast.success(t("profile.toast.password_changed"));
    closeDialog(DialogID.ChangePassword);
    passwordChange.new = "";
    passwordChange.current = "";
    passwordChange.loading = false;
  }

  async function logoutAllDevices() {
    const result = await confirm.open(t("profile.logout_all_confirm"));
    if (result.isCanceled) {
      return;
    }

    const { error } = await api.user.logoutAll();
    if (error) {
      toast.error(t("profile.toast.failed_logout_all"));
      return;
    }

    // Every session token was revoked server-side, including this one, so clear
    // the local session and send the user back to the login flow.
    toast.success(t("profile.toast.logout_all_success"));
    auth.invalidateSession();
    apiLog.clear();
    navigateTo("/");
  }

  // ---------------------------------------------------------------------------
  // API keys

  const apiKeys = ref<APIKeyOut[]>([]);
  const apiKeysLoading = ref(false);

  async function loadApiKeys() {
    apiKeysLoading.value = true;
    const { data, error } = await api.user.listApiKeys();
    apiKeysLoading.value = false;
    if (error) {
      toast.error(t("errors.api_failure") + String(error));
      return;
    }
    apiKeys.value = data ?? [];
  }

  onMounted(() => {
    void loadApiKeys();
  });

  const apiKeyForm = reactive({
    name: "",
    setExpiration: false,
    expiresAt: "",
    submitting: false,
  });

  function openCreateApiKey() {
    apiKeyForm.name = "";
    apiKeyForm.setExpiration = false;
    apiKeyForm.expiresAt = "";
    apiKeyForm.submitting = false;
    openDialog(DialogID.CreateApiKey);
  }

  const newApiKeyToken = ref<string | null>(null);

  async function submitCreateApiKey() {
    if (!apiKeyForm.name.trim()) return;
    apiKeyForm.submitting = true;

    let expiresAt: string | null = null;
    if (apiKeyForm.setExpiration && apiKeyForm.expiresAt) {
      // <input type="date"> gives YYYY-MM-DD; treat as end-of-day UTC so the
      // key remains valid through the chosen calendar day.
      expiresAt = new Date(apiKeyForm.expiresAt + "T23:59:59Z").toISOString();
    }

    const { data, error } = await api.user.createApiKey({
      name: apiKeyForm.name.trim(),
      expiresAt,
    });

    apiKeyForm.submitting = false;

    if (error || !data) {
      toast.error(t("profile.toast.failed_api_key_create"));
      return;
    }

    closeDialog(DialogID.CreateApiKey);
    newApiKeyToken.value = data.token;
    openDialog(DialogID.CreateApiKeyResult);
    toast.success(t("profile.toast.api_key_created"));
    await loadApiKeys();
  }

  async function copyApiKey() {
    if (!newApiKeyToken.value) return;
    try {
      await navigator.clipboard.writeText(newApiKeyToken.value);
      toast.success(t("profile.api_key_copied"));
    } catch {
      // Clipboard API can be blocked by the browser; surface no error toast,
      // the user can still copy manually from the visible field.
    }
  }

  function dismissApiKeyResult() {
    closeDialog(DialogID.CreateApiKeyResult);
    newApiKeyToken.value = null;
  }

  async function revokeApiKey(key: APIKeyOut) {
    const result = await confirm.open(t("profile.api_key_delete_confirm"));
    if (result.isCanceled) return;

    const { error } = await api.user.deleteApiKey(key.id);
    if (error) {
      toast.error(t("profile.toast.failed_api_key_delete"));
      return;
    }
    toast.success(t("profile.toast.api_key_deleted"));
    await loadApiKeys();
  }

  // --- Single sign-on (OIDC) linking ---------------------------------------
  const route = useRoute();
  const router = useRouter();
  const publicApi = usePublicApi();

  const { data: serverStatus } = useAsyncData("profile-status", async () => {
    const { data, error } = await publicApi.status();
    return error ? null : data;
  });
  const { data: self, refresh: refreshSelf } = useAsyncData("profile-self", async () => {
    const { data } = await api.user.self();
    return data?.item ?? null;
  });

  const ssoEnabled = computed(() => serverStatus.value?.oidc?.enabled === true);
  const ssoLinked = computed(() => !!self.value?.oidcSubject);
  const hasPassword = computed(() => self.value?.hasPassword !== false);

  const ssoConfirm = reactive({
    mode: "link" as "link" | "unlink",
    password: "",
    loading: false,
  });

  function openSsoConfirm(mode: "link" | "unlink") {
    ssoConfirm.mode = mode;
    ssoConfirm.password = "";
    ssoConfirm.loading = false;
    openDialog(DialogID.OIDCConfirm);
  }

  async function submitSsoConfirm() {
    ssoConfirm.loading = true;
    try {
      if (ssoConfirm.mode === "link") {
        const { data, error, response } = await api.user.startOidcLink(ssoConfirm.password);
        if (error || !data?.authUrl) {
          toast.error(
            response?.status === 401 ? t("profile.toast.sso_wrong_password") : t("profile.toast.failed_sso_link")
          );
          return;
        }
        // Hand off to the identity provider; it redirects back to this page.
        window.location.href = data.authUrl;
        return;
      }

      const { error, response } = await api.user.unlinkOidc(ssoConfirm.password);
      if (error) {
        toast.error(
          response?.status === 401 ? t("profile.toast.sso_wrong_password") : t("profile.toast.failed_sso_unlink")
        );
        return;
      }
      toast.success(t("profile.toast.sso_unlinked"));
      closeDialog(DialogID.OIDCConfirm);
      await refreshSelf();
    } finally {
      ssoConfirm.password = "";
      ssoConfirm.loading = false;
    }
  }

  // Report the outcome of a link flow, which returns here from the provider.
  onMounted(() => {
    const linked = route.query.oidc_linked;
    const linkError = route.query.oidc_error;
    if (!linked && typeof linkError !== "string") {
      return;
    }

    if (linked) {
      toast.success(t("profile.toast.sso_linked"));
    } else if (typeof linkError === "string" && linkError.startsWith("oidc_link_")) {
      toast.error(t(`profile.toast.${linkError}`));
    }

    const query = { ...route.query };
    delete query.oidc_linked;
    delete query.oidc_error;
    router.replace({ query });
  });
</script>

<template>
  <div>
    <Dialog :dialog-id="DialogID.DuplicateSettings">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{ $t("items.duplicate.title") }}</DialogTitle>
        </DialogHeader>
        <ItemDuplicateSettings v-model="preferences.duplicateSettings" />
        <p class="text-sm text-muted-foreground">
          {{ $t("items.duplicate.override_instructions") }}
        </p>
      </DialogContent>
    </Dialog>

    <Dialog :dialog-id="DialogID.CreateApiKey">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{ $t("profile.api_key_create") }}</DialogTitle>
        </DialogHeader>

        <form @submit.prevent="submitCreateApiKey">
          <FormTextField
            v-model="apiKeyForm.name"
            :label="$t('profile.api_key_name')"
            :placeholder="$t('profile.api_key_name_placeholder')"
            :required="true"
            class="mb-2"
          />
          <div class="mb-2 max-w-[260px]">
            <FormCheckbox v-model="apiKeyForm.setExpiration" :label="$t('profile.api_key_set_expiration')" />
          </div>
          <p v-if="!apiKeyForm.setExpiration" class="mb-2 text-sm text-muted-foreground">
            {{ $t("profile.api_key_default_expiration") }}
          </p>
          <div v-if="apiKeyForm.setExpiration" class="mb-2">
            <label class="mb-1 block text-sm font-medium">{{ $t("profile.api_key_expires_at") }}</label>
            <input
              v-model="apiKeyForm.expiresAt"
              type="date"
              class="w-full rounded-md border bg-background px-3 py-2 text-sm"
              :required="apiKeyForm.setExpiration"
            />
          </div>

          <DialogFooter>
            <Button v-write-guard :disabled="apiKeyForm.submitting || !apiKeyForm.name.trim()" type="submit">
              <MdiLoading v-if="apiKeyForm.submitting" class="animate-spin" />
              {{ $t("global.create") }}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>

    <Dialog :dialog-id="DialogID.CreateApiKeyResult">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{ $t("profile.api_key_token_label") }}</DialogTitle>
        </DialogHeader>

        <p class="text-sm text-muted-foreground">{{ $t("profile.api_key_token_warning") }}</p>

        <div class="flex items-center gap-2">
          <input
            :value="newApiKeyToken ?? ''"
            readonly
            class="w-full rounded-md border bg-muted px-3 py-2 font-mono text-sm"
            @focus="($event.target as HTMLInputElement).select()"
          />
          <Button variant="secondary" size="icon" :aria-label="$t('profile.api_key_copy')" @click="copyApiKey">
            <MdiContentCopy />
          </Button>
        </div>

        <DialogFooter>
          <Button @click="dismissApiKeyResult">{{ $t("global.close") }}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <Dialog :dialog-id="DialogID.OIDCConfirm">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            {{
              ssoConfirm.mode === "link" ? $t("profile.sso_confirm_link_title") : $t("profile.sso_confirm_unlink_title")
            }}
          </DialogTitle>
        </DialogHeader>

        <form id="sso-confirm-form" name="sso-confirm" method="post" @submit.prevent="submitSsoConfirm">
          <p class="mb-2 text-sm text-muted-foreground">{{ $t("profile.sso_confirm_description") }}</p>
          <FormPassword
            id="sso-current-password"
            v-model="ssoConfirm.password"
            :label="$t('profile.current_password')"
            name="current-password"
            autocomplete="current-password"
            placeholder=""
            :required="true"
          />

          <DialogFooter class="mt-4">
            <Button v-write-guard :disabled="!ssoConfirm.password || ssoConfirm.loading" type="submit">
              <MdiLoading v-if="ssoConfirm.loading" class="animate-spin" />
              {{ ssoConfirm.mode === "link" ? $t("profile.sso_link") : $t("profile.sso_unlink") }}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>

    <Dialog :dialog-id="DialogID.ChangePassword">
      <DialogContent>
        <DialogHeader>
          <DialogTitle> {{ $t("profile.change_password") }} </DialogTitle>
        </DialogHeader>

        <form id="change-password-form" name="change-password" method="post" @submit.prevent="changePassword">
          <FormPassword
            id="current-password"
            v-model="passwordChange.current"
            :label="$t('profile.current_password')"
            name="current-password"
            autocomplete="current-password"
            placeholder=""
            :required="true"
            class="mb-2"
          />
          <FormPassword
            id="new-password"
            v-model="passwordChange.new"
            :label="$t('profile.new_password')"
            name="new-password"
            autocomplete="new-password"
            placeholder=""
            :min-length="PASSWORD_MIN_LENGTH"
            :passwordrules="PASSWORD_RULES"
            :required="true"
          />
          <PasswordScore v-model:valid="passwordChange.isValid" :password="passwordChange.new" />

          <DialogFooter>
            <Button v-write-guard :disabled="!passwordChange.isValid || passwordChange.loading" type="submit">
              <MdiLoading v-if="passwordChange.loading" class="animate-spin" />
              {{ $t("global.submit") }}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>

    <BaseContainer class="flex flex-col gap-4">
      <BaseCard plain-title>
        <template #title>
          <BaseSectionHeader as="h1">
            <MdiAccount class="-mt-1 mr-2" aria-hidden="true" />
            <span> {{ $t("profile.user_profile") }} </span>
            <template #description> {{ $t("profile.user_profile_sub") }} </template>
          </BaseSectionHeader>
        </template>

        <DetailsSection :details="details" />

        <div class="p-4">
          <div class="flex gap-2">
            <Button v-write-guard variant="secondary" size="sm" @click="openDialog(DialogID.ChangePassword)">
              {{ $t("profile.change_password") }}
            </Button>
            <Button v-write-guard variant="secondary" size="sm" @click="logoutAllDevices">
              {{ $t("profile.logout_all_devices") }}
            </Button>
            <Button variant="secondary" size="sm" @click="openDialog(DialogID.DuplicateSettings)">
              {{ $t("items.duplicate.title") }}
            </Button>
          </div>
        </div>
        <LanguageSelector />
      </BaseCard>

      <BaseCard v-if="ssoEnabled" plain-title>
        <template #title>
          <BaseSectionHeader>
            <MdiShieldAccount class="-mt-1 mr-2" aria-hidden="true" />
            <span>{{ $t("profile.sso") }}</span>
            <template #description>{{ $t("profile.sso_sub") }}</template>
          </BaseSectionHeader>
        </template>

        <div class="space-y-3 px-4 pb-4 text-sm">
          <p>{{ ssoLinked ? $t("profile.sso_linked") : $t("profile.sso_not_linked") }}</p>
          <p v-if="ssoLinked && !hasPassword" class="text-muted-foreground">{{ $t("profile.sso_no_password") }}</p>
          <div v-if="hasPassword">
            <Button v-if="!ssoLinked" v-write-guard variant="secondary" size="sm" @click="openSsoConfirm('link')">
              {{ $t("profile.sso_link") }}
            </Button>
            <Button v-else v-write-guard variant="secondary" size="sm" @click="openSsoConfirm('unlink')">
              {{ $t("profile.sso_unlink") }}
            </Button>
          </div>
        </div>
      </BaseCard>

      <BaseCard plain-title>
        <template #title>
          <BaseSectionHeader>
            <MdiKeyVariant class="-mt-1 mr-2" />
            <span>{{ $t("profile.api_keys") }}</span>
            <template #description>{{ $t("profile.api_keys_sub") }}</template>
          </BaseSectionHeader>
        </template>

        <div class="px-4 pb-4">
          <div class="mx-1 divide-y rounded-md border">
            <p v-if="!apiKeysLoading && apiKeys.length === 0" class="p-2 text-center text-sm">
              {{ $t("profile.no_api_keys") }}
            </p>
            <article v-for="k in apiKeys" :key="k.id" class="p-2">
              <div class="flex flex-wrap items-center gap-2">
                <p class="mr-auto text-lg">{{ k.name }}</p>
                <Button
                  v-write-guard
                  variant="destructive"
                  size="icon"
                  :aria-label="$t('global.delete')"
                  @click="revokeApiKey(k)"
                >
                  <MdiDelete />
                </Button>
              </div>
              <div class="flex flex-wrap justify-between gap-x-4 gap-y-1 py-1 text-sm text-muted-foreground">
                <p>
                  {{ $t("profile.api_key_created") }}:
                  <DateTime format="relative" datetime-type="time" :date="k.createdAt" />
                </p>
                <p>
                  {{ $t("profile.api_key_last_used") }}:
                  <template v-if="k.lastUsedAt">
                    <DateTime format="relative" datetime-type="time" :date="k.lastUsedAt" />
                  </template>
                  <template v-else>{{ $t("profile.api_key_never_used") }}</template>
                </p>
                <p>
                  {{ $t("profile.api_key_expires_at") }}:
                  <template v-if="k.expiresAt">
                    <DateTime format="human" datetime-type="date" :date="k.expiresAt" />
                  </template>
                  <template v-else>{{ $t("profile.api_key_no_expiration") }}</template>
                </p>
              </div>
            </article>
          </div>

          <div class="mt-4">
            <Button v-write-guard variant="secondary" size="sm" @click="openCreateApiKey">
              {{ $t("profile.api_key_create") }}
            </Button>
          </div>
        </div>
      </BaseCard>

      <ProfilePasskeys />

      <ProfileWorkloadIdentity />

      <ProfileOfflineData />

      <ProfileListSettings />

      <ProfileProductLookupSettings />

      <BaseCard plain-title>
        <template #title>
          <BaseSectionHeader>
            <span> {{ $t("box_code.labels.title") }} </span>
            <template #description>{{ $t("box_code.labels.description") }}</template>
          </BaseSectionHeader>
        </template>
        <div class="px-4 pb-4">
          <Button variant="secondary" size="sm" @click="navigateTo('/box/labels')">
            {{ $t("box_code.labels.title") }}
          </Button>
        </div>
      </BaseCard>

      <BaseCard plain-title>
        <template #title>
          <BaseSectionHeader>
            <span> {{ $t("diagnostics.title") }} </span>
            <template #description> {{ $t("diagnostics.subtitle") }} </template>
          </BaseSectionHeader>
        </template>
        <div class="border-t-2 p-4 px-6">
          <Button as-child size="sm" variant="secondary">
            <NuxtLink to="/diagnostics">{{ $t("diagnostics.open") }}</NuxtLink>
          </Button>
        </div>
      </BaseCard>

      <!-- TODO: Remove this notice once users are familiar with the collection-based settings. -->
      <BaseCard plain-title>
        <template #title>
          <BaseSectionHeader>
            <span> {{ $t("profile.moved_notice_title") }} </span>
            <template #description>
              {{ $t("profile.moved_notice_description") }}
            </template>
          </BaseSectionHeader>
        </template>

        <div class="space-y-2 px-4 pb-4 text-sm text-muted-foreground">
          <p>
            {{ $t("profile.moved_notice_body") }}
          </p>
          <div class="flex flex-wrap gap-2">
            <NuxtLink to="/collection/settings" class="text-primary underline">
              {{ $t("profile.moved_notice_link_settings") }}
            </NuxtLink>
            <NuxtLink to="/collection/notifiers" class="text-primary underline">
              {{ $t("profile.moved_notice_link_notifiers") }}
            </NuxtLink>
            <NuxtLink to="/collection/invites" class="text-primary underline">
              {{ $t("profile.moved_notice_link_invites") }}
            </NuxtLink>
          </div>
        </div>
      </BaseCard>
      <BaseCard plain-title>
        <template #title>
          <BaseSectionHeader>
            <MdiFill class="mr-2" />
            <span> {{ $t("profile.theme_settings") }} </span>
            <template #description>
              {{ $t("profile.theme_settings_sub") }}
            </template>
          </BaseSectionHeader>
        </template>

        <div class="px-4 pb-4">
          <div class="mb-3 flex gap-2">
            <Button variant="secondary" size="sm" @click="setDisplayHeader">
              {{ $t("profile.display_legacy_header", { currentValue: preferences.displayLegacyHeader }) }}
            </Button>
            <Button variant="secondary" size="sm" @click="setLegacyImageFit">
              {{ $t("profile.legacy_image_fit", { currentValue: preferences.legacyImageFit }) }}
            </Button>
          </div>
          <ThemePicker />
        </div>
      </BaseCard>

      <BaseCard plain-title>
        <template #title>
          <BaseSectionHeader>
            <MdiCellphone class="mr-2" aria-hidden="true" />
            <span> {{ $t("profile.mobile_tab_bar") }} </span>
            <template #description> {{ $t("profile.mobile_tab_bar_sub") }} </template>
          </BaseSectionHeader>
        </template>

        <div class="grid gap-3 px-4 pb-4 sm:grid-cols-2">
          <div>
            <Label for="mobileCenterAction">{{ $t("profile.mobile_center_action") }}</Label>
            <Select v-model="preferences.mobileCenterAction">
              <SelectTrigger id="mobileCenterAction">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="add">{{ $t("components.app.bottom_tab_bar.add") }}</SelectItem>
                <SelectItem value="scan">{{ $t("components.app.bottom_tab_bar.scan") }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div>
            <Label for="mobilePrimaryTab">{{ $t("profile.mobile_primary_tab") }}</Label>
            <Select v-model="preferences.mobilePrimaryTab">
              <SelectTrigger id="mobilePrimaryTab">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="locations">{{ $t("menu.locations") }}</SelectItem>
                <SelectItem value="tags">{{ $t("global.tags") }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
      </BaseCard>

      <BaseCard plain-title>
        <template #title>
          <BaseSectionHeader>
            <MdiDelete class="-mt-1 mr-2" />
            <span> {{ $t("profile.delete_account") }} </span>
            <template #description> {{ $t("profile.delete_account_sub") }} </template>
          </BaseSectionHeader>
        </template>
        <div class="border-t-2 p-4 px-6">
          <Button v-write-guard size="sm" variant="destructive" @click="deleteProfile">
            {{ $t("profile.delete_account") }}
          </Button>
        </div>
      </BaseCard>
    </BaseContainer>
  </div>
</template>

<style scoped></style>
