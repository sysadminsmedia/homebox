<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import MdiGithub from "~icons/mdi/github";
  import MdiDiscord from "~icons/mdi/discord";
  import MdiFolder from "~icons/mdi/folder";
  import MdiAccount from "~icons/mdi/account";
  import MdiAccountPlus from "~icons/mdi/account-plus";
  import MdiLogin from "~icons/mdi/login";
  import MdiArrowRight from "~icons/mdi/arrow-right";
  import MdiLock from "~icons/mdi/lock";
  import MdiMastodon from "~icons/mdi/mastodon";
  import { Card, CardContent, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
  import { Button } from "@/components/ui/button";
  import LanguageSelector from "~/components/App/LanguageSelector.vue";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import AppLogo from "~/components/App/Logo.vue";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormPassword from "~/components/Form/Password.vue";
  import FormCheckbox from "~/components/Form/Checkbox.vue";
  import FoundItemCard from "~/components/App/FoundItemCard.vue";
  import PasswordScore from "~/components/global/PasswordScore.vue";
  import { PASSWORD_MIN_LENGTH, PASSWORD_RULES } from "~/lib/passwords";
  import { contactTarget } from "~/lib/contact-target";

  const { t } = useI18n();

  useHead({
    title: "HomeBox | " + t("index.title"),
  });

  definePageMeta({
    layout: "empty",
    middleware: [
      () => {
        const ctx = useAuthContext();
        const route = useRoute();
        if (ctx.isAuthorized()) {
          // Preserve invitation token when redirecting authenticated users
          if (route.query.token) {
            return `/home?token=${encodeURIComponent(route.query.token as string)}`;
          }
          return "/home";
        } else {
          console.log("Logged out, clearing collectionId preference");
          const prefs = useViewPreferences();
          if (prefs.value.collectionId) {
            prefs.value.collectionId = null;
          }
        }
      },
    ],
  });

  const ctx = useAuthContext();

  const api = usePublicApi();
  // Use ref for OIDC error state management
  const oidcError = ref<string | null>(null);
  const shownErrorMessage = ref(false);

  const { data: status } = useAsyncData(async () => {
    const { data } = await api.status();

    if (data.demo) {
      username.value = "demo@example.com";
      password.value = "demodemo";
    }
    return data;
  });

  whenever(status, status => {
    if (status?.demo) {
      email.value = "demo@example.com";
      loginPassword.value = "demodemo";
    }
  });

  // Where the visitor was headed before being sent here, e.g. from a QR code on a label.
  const redirectTo = useState<string | null>("authRedirect");

  // Contact details for whoever found a labelled item. Null if the lookup failed.
  const { data: contact, status: contactStatus } = useAsyncData(async () => {
    const { data, error } = await api.contact(contactTarget(redirectTo.value));
    return error ? null : data;
  });

  const hasContact = computed(() => Boolean(contact.value?.message || contact.value?.details));

  // Auto-redirect to OIDC if autoRedirect is enabled, but not if there's an OIDC initialization error,
  // and not if there are contact details, which a finder would never see on the identity provider.
  watch([status, contactStatus], ([status, contactStatus]) => {
    const contactSettled = contactStatus === "success" || contactStatus === "error";
    if (
      status?.oidc?.enabled &&
      status?.oidc?.initialized &&
      status?.oidc?.autoRedirect &&
      contactSettled &&
      !hasContact.value &&
      !oidcError.value &&
      !shownErrorMessage.value
    ) {
      loginWithOIDC();
    }
  });

  const isEvilAccentTheme = useIsThemeInList([
    "bumblebee",
    "corporate",
    "forest",
    "pastel",
    "wireframe",
    "black",
    "dracula",
    "autumn",
    "acid",
  ]);
  // Themes whose foreground colour is unreadable on the primary-coloured header.
  const isEvilForegroundTheme = useIsThemeInList(["homebox", "light", "aqua", "fantasy", "autumn", "night"]);
  const isLofiTheme = useIsThemeInList(["lofi"]);

  const route = useRoute();
  const router = useRouter();

  const username = ref("");
  const email = ref("");
  const password = ref("");
  const canRegister = ref(false);
  const remember = ref(false);

  const groupToken = computed<string>({
    get() {
      const params = route.query.token;

      if (typeof params === "string") {
        return params;
      }

      return "";
    },
    set(v) {
      router.push({
        query: {
          token: v,
        },
      });
    },
  });

  async function registerUser() {
    loading.value = true;

    const emailRegex = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

    if (!emailRegex.test(email.value)) {
      toast.error(t("index.toast.invalid_email"));
      loading.value = false;
      return;
    }

    const { error } = await api.register({
      name: username.value,
      email: email.value,
      password: password.value,
      token: groupToken.value,
    });

    if (error) {
      toast.error(t("index.toast.problem_registering"), {
        classes: {
          title: "login-error",
        },
      });
      return;
    }

    toast.success(t("index.toast.user_registered"));

    loading.value = false;
    registerForm.value = false;
  }

  onMounted(() => {
    if (groupToken.value !== "") {
      registerForm.value = true;
    }

    // Handle OIDC error notifications from URL parameters
    const oidcErrorParam = route.query.oidc_error;
    if (typeof oidcErrorParam === "string" && oidcErrorParam.startsWith("oidc_")) {
      // Set the error state to prevent auto-redirect
      oidcError.value = oidcErrorParam;
      shownErrorMessage.value = true;

      const translationKey = `index.toast.${oidcErrorParam}`;
      let errorMessage = t(translationKey);

      // If there are additional details, append them
      const details = route.query.details;
      if (typeof details === "string" && details.trim() !== "") {
        errorMessage += `: ${details}`;
      }

      toast.error(errorMessage);

      // Clean up the URL by removing the error parameters
      const newQuery = { ...route.query };
      delete newQuery.oidc_error;
      delete newQuery.details;
      router.replace({ query: newQuery });

      // Clear the error state after showing the message
      oidcError.value = null;
    }
  });

  const loading = ref(false);
  const loginPassword = ref("");

  async function login() {
    loading.value = true;
    const { error } = await ctx.login(api, email.value, loginPassword.value, remember.value);

    if (error) {
      toast.error(t("index.toast.invalid_email_password"), {
        classes: {
          title: "login-error",
        },
      });
      loading.value = false;
      return;
    }

    toast.success(t("index.toast.login_success"));

    navigateTo(redirectTo.value || "/home");
    redirectTo.value = null;
    loading.value = false;
  }

  function loginWithOIDC() {
    const base = useAppBase();
    window.location.href = base + "api/v1/users/login/oidc";
  }

  const [registerForm, toggleLogin] = useToggle();
</script>

<template>
  <div class="relative flex min-h-screen flex-col">
    <div class="pointer-events-none absolute top-0 z-0 min-w-full fill-primary">
      <div class="flex min-h-[20vh] flex-col bg-primary" />
      <svg
        class="fill-primary drop-shadow-xl"
        xmlns="http://www.w3.org/2000/svg"
        viewBox="0 0 1440 320"
        preserveAspectRatio="none"
      >
        <path
          fill-opacity="1"
          d="M0,32L80,69.3C160,107,320,181,480,181.3C640,181,800,107,960,117.3C1120,128,1280,224,1360,272L1440,320L1440,0L1360,0C1280,0,1120,0,960,0C800,0,640,0,480,0C320,0,160,0,80,0L0,0Z"
        />
      </svg>
    </div>
    <div class="relative z-10">
      <header
        class="mx-auto p-4 sm:flex sm:items-end sm:p-6 lg:p-14"
        :class="{
          'text-accent': !isEvilAccentTheme,
          'text-white': isLofiTheme,
        }"
      >
        <div class="z-10">
          <h1 class="mt-1 flex text-4xl font-bold tracking-tight sm:text-5xl lg:text-6xl">
            <span class="contents" aria-hidden="true">
              HomeB
              <AppLogo class="-mb-4 w-12" />
              x
            </span>
            <span class="sr-only">HomeBox</span>
          </h1>
          <p
            class="ml-1 text-lg"
            :class="{
              'text-foreground': !isEvilForegroundTheme,
              'text-white': isLofiTheme,
            }"
          >
            {{ $t("index.tagline") }}
          </p>
        </div>
        <TooltipProvider :delay-duration="0">
          <div class="z-10 ml-auto mt-6 flex items-center gap-4 sm:mt-0">
            <Tooltip>
              <TooltipTrigger as-child>
                <a
                  href="https://github.com/sysadminsmedia/homebox"
                  target="_blank"
                  rel="noopener noreferrer"
                  :aria-label="$t('global.github')"
                >
                  <MdiGithub class="size-8" aria-hidden="true" />
                </a>
              </TooltipTrigger>
              <TooltipContent>{{ $t("global.github") }}</TooltipContent>
            </Tooltip>

            <Tooltip>
              <TooltipTrigger as-child>
                <a
                  href="https://noc.social/@sysadminszone"
                  target="_blank"
                  rel="noopener noreferrer"
                  :aria-label="$t('global.follow_dev')"
                >
                  <MdiMastodon class="size-8" aria-hidden="true" />
                </a>
              </TooltipTrigger>
              <TooltipContent>{{ $t("global.follow_dev") }}</TooltipContent>
            </Tooltip>

            <Tooltip>
              <TooltipTrigger as-child>
                <a
                  href="https://discord.gg/aY4DCkpNA9"
                  target="_blank"
                  rel="noopener noreferrer"
                  :aria-label="$t('global.join_discord')"
                >
                  <MdiDiscord class="size-8" aria-hidden="true" />
                </a>
              </TooltipTrigger>
              <TooltipContent>{{ $t("global.join_discord") }}</TooltipContent>
            </Tooltip>

            <Tooltip>
              <TooltipTrigger as-child>
                <a
                  href="https://homebox.software/en/"
                  target="_blank"
                  rel="noopener noreferrer"
                  :aria-label="$t('global.read_docs')"
                >
                  <MdiFolder class="size-8" aria-hidden="true" />
                </a>
              </TooltipTrigger>
              <TooltipContent>{{ $t("global.read_docs") }}</TooltipContent>
            </Tooltip>

            <LanguageSelector class="z-10 text-primary" :expanded="false" />
          </div>
        </TooltipProvider>
      </header>
      <div class="grid min-h-[50vh] p-6 sm:place-items-center">
        <div>
          <FoundItemCard v-if="contact && hasContact" :contact="contact" />
          <Transition name="slide-fade">
            <form v-if="registerForm" id="register-form" name="register" method="post" @submit.prevent="registerUser">
              <Card class="md:w-[500px]">
                <CardHeader>
                  <CardTitle as="h2" class="flex items-center gap-2">
                    <MdiAccount class="mr-1 size-7" />
                    {{ $t("index.register") }}
                  </CardTitle>
                </CardHeader>
                <CardContent class="flex flex-col gap-2">
                  <FormTextField
                    id="register-email"
                    v-model="email"
                    :label="$t('index.set_email')"
                    type="email"
                    name="email"
                    autocomplete="username"
                    :required="true"
                    data-testid="email-input"
                  />
                  <FormTextField
                    id="register-name"
                    v-model="username"
                    :label="$t('index.set_name')"
                    name="name"
                    autocomplete="name"
                    :required="true"
                    data-testid="name-input"
                  />
                  <div v-if="!(groupToken == '')" class="pb-1 pt-4 text-center">
                    <p>{{ $t("index.joining_group") }}</p>
                    <button type="button" class="text-xs underline" @click="groupToken = ''">
                      {{ $t("index.dont_join_group") }}
                    </button>
                  </div>
                  <FormPassword
                    id="register-password"
                    v-model="password"
                    :label="$t('index.set_password')"
                    name="new-password"
                    autocomplete="new-password"
                    :min-length="PASSWORD_MIN_LENGTH"
                    :passwordrules="PASSWORD_RULES"
                    :required="true"
                    data-testid="password-input"
                  />
                  <PasswordScore v-model:valid="canRegister" :password="password" />
                </CardContent>
                <CardFooter>
                  <Button
                    data-testid="confirm-register-button"
                    class="w-full"
                    type="submit"
                    :class="loading ? 'loading' : ''"
                    :disabled="loading || !canRegister"
                  >
                    {{ $t("index.register") }}
                  </Button>
                </CardFooter>
              </Card>
            </form>
            <form v-else id="login-form" name="login" method="post" @submit.prevent="login">
              <Card class="md:w-[500px]">
                <CardHeader>
                  <CardTitle as="h2" class="flex items-center gap-2">
                    <MdiAccount class="mr-1 size-7" />
                    {{ $t("index.login") }}
                  </CardTitle>
                </CardHeader>
                <CardContent v-if="status?.oidc?.allowLocal !== false" class="flex flex-col gap-2">
                  <template v-if="status && status.demo">
                    <p class="text-center text-xs italic">
                      {{ $t("global.demo_instance") }}
                    </p>
                    <p class="text-center text-xs">
                      <b>{{ $t("global.email") }}</b> demo@example.com
                    </p>
                    <p class="text-center text-xs">
                      <b>{{ $t("global.password") }}</b> demodemo
                    </p>
                  </template>
                  <FormTextField
                    id="login-username"
                    v-model="email"
                    :label="$t('global.email')"
                    name="username"
                    autocomplete="username"
                    :required="true"
                  />
                  <FormPassword
                    id="login-password"
                    v-model="loginPassword"
                    :label="$t('global.password')"
                    name="password"
                    autocomplete="current-password"
                    :required="true"
                  />
                  <div class="flex items-center justify-between">
                    <div class="max-w-[140px]">
                      <FormCheckbox v-model="remember" :label="$t('index.remember_me')" />
                    </div>
                    <NuxtLink to="/forgot-password" class="text-sm hover:underline">
                      {{ $t("index.forgot_password") }}
                    </NuxtLink>
                  </div>
                </CardContent>
                <CardFooter class="flex flex-col gap-2">
                  <Button
                    v-if="status?.oidc?.allowLocal !== false"
                    class="w-full"
                    type="submit"
                    :class="loading ? 'loading' : ''"
                    :disabled="loading"
                  >
                    {{ $t("index.login") }}
                  </Button>

                  <div
                    v-if="status?.oidc?.enabled && status?.oidc?.initialized && status?.oidc?.allowLocal !== false"
                    class="flex w-full items-center gap-2"
                  >
                    <hr class="flex-1" />
                    <span class="text-xs text-muted-foreground">{{ $t("index.or") }}</span>
                    <hr class="flex-1" />
                  </div>

                  <Button
                    v-if="status?.oidc?.enabled && status?.oidc?.initialized"
                    type="button"
                    variant="outline"
                    class="w-full"
                    @click="loginWithOIDC"
                  >
                    {{ status.oidc.buttonText || "Sign in with OIDC" }}
                  </Button>

                  <p
                    v-if="status?.oidc?.enabled && !status?.oidc?.initialized && status?.oidc?.allowLocal === false"
                    class="text-center text-sm text-destructive"
                  >
                    {{ $t("index.oidc_unavailable") }}
                  </p>
                </CardFooter>
              </Card>
            </form>
          </Transition>
          <div class="mt-6 text-center">
            <Button
              v-if="status && status.allowRegistration && status?.oidc?.allowLocal !== false"
              class="group"
              variant="link"
              data-testid="register-button"
              @click="() => toggleLogin()"
            >
              <div class="relative mx-2">
                <div
                  class="absolute inset-0 flex items-center justify-center transition-transform duration-300 group-hover:rotate-[360deg]"
                >
                  <MdiAccountPlus v-if="!registerForm" class="size-5 group-hover:hidden" />
                  <MdiLogin v-else class="size-5 group-hover:hidden" />
                  <MdiArrowRight class="hidden size-5 group-hover:block" />
                </div>
              </div>
              {{ registerForm ? $t("index.login") : $t("index.register") }}
            </Button>
            <p v-else class="inline-flex items-center gap-2 text-sm italic">
              <MdiLock class="inline-block size-4" />
              {{ $t("index.disabled_registration") }}
            </p>
          </div>
        </div>
      </div>
    </div>
    <footer class="bottom-0 mt-auto w-full pb-4 text-center">
      <p v-if="status" class="text-center text-sm">
        {{ $t("global.build", { build: status.build.commit }) }}
      </p>
      <!-- Outside the status check: an unreachable server is when this is wanted. -->
      <NuxtLink to="/diagnostics" class="text-sm underline">{{ $t("diagnostics.title") }}</NuxtLink>
    </footer>
  </div>
</template>

<style lang="css" scoped>
  .slide-fade-enter-active {
    transition: all 0.2s ease-out;
  }

  .slide-fade-enter-from,
  .slide-fade-leave-to {
    position: absolute;
    transform: translateX(20px);
    opacity: 0;
  }

  progress[value]::-webkit-progress-value {
    transition: width 0.5s;
  }
</style>
