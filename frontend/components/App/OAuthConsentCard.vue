<script setup lang="ts">
  import MdiShieldCheck from "~icons/mdi/shield-check";
  import MdiAlertCircle from "~icons/mdi/alert-circle";
  import MdiLoading from "~icons/mdi/loading";
  import { Card, CardContent, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
  import { Button } from "@/components/ui/button";
  import { Checkbox } from "@/components/ui/checkbox";
  import { Label } from "@/components/ui/label";
  import type { OAuthScopeItem } from "~/lib/api/public";
  import {
    areAllScopesGranted,
    highestScopesPerDomain,
    isScopeChecked,
    isScopeImplied,
    toggleScopeSelection,
  } from "~/lib/oauth-scopes";

  const props = defineProps<{
    clientName?: string;
    redirectHost?: string;
    scopes?: OAuthScopeItem[];
    availableScopes?: OAuthScopeItem[];
    sessionEmail?: string;
    errorMessage?: string;
    busy?: boolean;
  }>();

  const emit = defineEmits<{
    approve: [scopes?: string[]];
    deny: [];
    switchAccount: [];
    backHome: [];
  }>();

  const idPrefix = useId();
  const selectedScopes = ref<string[]>([]);

  const requestedScopeNames = computed(() => new Set((props.scopes ?? []).map(scope => scope.name)));
  const availableScopeNames = computed(() => (props.availableScopes ?? []).map(scope => scope.name));
  const hasSelectableScopes = computed(() => Boolean(props.availableScopes && props.availableScopes.length > 0));
  const allScopesSelected = computed(() => areAllScopesGranted(selectedScopes.value, availableScopeNames.value));
  const noScopeSelected = computed(() => hasSelectableScopes.value && selectedScopes.value.length === 0);

  function resetToRequested() {
    selectedScopes.value = (props.scopes ?? []).map(scope => scope.name);
  }

  function selectAllScopes() {
    selectedScopes.value = highestScopesPerDomain(availableScopeNames.value);
  }

  function onToggleScope(scopeName: string, checked: boolean | "indeterminate") {
    selectedScopes.value = toggleScopeSelection(selectedScopes.value, scopeName, checked === true);
  }

  function scopeId(scopeName: string) {
    return `${idPrefix}-scope-${scopeName.replaceAll(":", "-")}`;
  }

  function handleApprove() {
    if (noScopeSelected.value) return;
    emit("approve", hasSelectableScopes.value ? [...selectedScopes.value] : undefined);
  }

  watch(
    () => [props.scopes, props.availableScopes] as const,
    () => {
      resetToRequested();
    },
    { immediate: true }
  );
</script>

<template>
  <Card class="md:w-[500px]" data-testid="oauth-consent-card">
    <template v-if="errorMessage">
      <CardHeader>
        <CardTitle as="h2" class="flex items-center gap-2 text-destructive">
          <MdiAlertCircle class="mr-1 size-7 shrink-0" aria-hidden="true" />
          {{ $t("index.oauth.invalid_title") }}
        </CardTitle>
      </CardHeader>
      <CardContent class="space-y-2 text-sm text-muted-foreground">
        <p>{{ errorMessage }}</p>
      </CardContent>
      <CardFooter>
        <Button class="w-full" type="button" @click="emit('backHome')">
          {{ $t("index.oauth.back_home") }}
        </Button>
      </CardFooter>
    </template>

    <template v-else>
      <CardHeader>
        <CardTitle as="h2" class="flex items-center gap-2">
          <MdiShieldCheck class="mr-1 size-7 shrink-0" aria-hidden="true" />
          {{ $t("index.oauth.title") }}
        </CardTitle>
      </CardHeader>
      <CardContent class="space-y-3 text-sm">
        <p class="leading-relaxed">
          <bdi
            dir="auto"
            class="inline-block max-w-full break-words align-bottom font-semibold text-foreground"
            data-testid="oauth-client-name"
          >
            {{ clientName || $t("index.oauth.unnamed_client") }}
          </bdi>
          {{ " " }}
          {{ $t("index.oauth.request_summary") }}
        </p>

        <div class="rounded-md border bg-muted/40 p-3 text-xs text-muted-foreground">
          <div v-if="hasSelectableScopes" class="mb-2" data-testid="oauth-scopes-list">
            <div class="mb-2 flex items-center justify-between gap-2">
              <p class="font-medium text-foreground">{{ $t("index.oauth.scopes_heading") }}</p>
              <button
                type="button"
                class="text-xs font-medium text-primary underline-offset-4 hover:underline disabled:opacity-50"
                :disabled="busy"
                data-testid="oauth-scopes-toggle-all"
                @click="allScopesSelected ? resetToRequested() : selectAllScopes()"
              >
                {{ allScopesSelected ? $t("index.oauth.use_requested") : $t("index.oauth.select_all") }}
              </button>
            </div>
            <div class="max-h-64 space-y-2 overflow-y-auto pr-1">
              <div v-for="scope in availableScopes" :key="scope.name" class="flex items-start gap-2.5">
                <Checkbox
                  :id="scopeId(scope.name)"
                  class="mt-0.5"
                  :model-value="isScopeChecked(selectedScopes, scope.name)"
                  :disabled="busy || isScopeImplied(selectedScopes, scope.name)"
                  :data-testid="`oauth-scope-checkbox-${scope.name}`"
                  @update:model-value="value => onToggleScope(scope.name, value)"
                />
                <Label :for="scopeId(scope.name)" class="cursor-pointer font-normal leading-snug">
                  <span class="flex flex-wrap items-center gap-1.5">
                    <bdi dir="ltr" class="font-mono font-semibold text-foreground">{{ scope.name }}</bdi>
                    <span
                      v-if="requestedScopeNames.has(scope.name)"
                      class="rounded bg-primary/10 px-1.5 py-0.5 text-[10px] font-medium text-primary"
                    >
                      {{ $t("index.oauth.scopes_requested") }}
                    </span>
                    <span
                      v-if="isScopeImplied(selectedScopes, scope.name)"
                      class="rounded bg-muted px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground"
                    >
                      {{ $t("index.oauth.scopes_included") }}
                    </span>
                  </span>
                  <span v-if="scope.description" class="mt-0.5 block text-muted-foreground">
                    {{ scope.description }}
                  </span>
                </Label>
              </div>
            </div>
            <p v-if="noScopeSelected" class="mt-2 font-medium text-destructive" data-testid="oauth-scopes-required">
              {{ $t("index.oauth.scopes_required") }}
            </p>
          </div>
          <div v-else-if="scopes && scopes.length > 0" class="mb-2" data-testid="oauth-scopes-list">
            <p class="font-medium text-foreground">{{ $t("index.oauth.scopes_heading") }}</p>
            <ul class="mt-1 list-disc space-y-1 pl-4">
              <li v-for="scope in scopes" :key="scope.name">
                <bdi dir="ltr" class="font-mono font-semibold text-foreground">{{ scope.name }}</bdi>
                <span v-if="scope.description"> — {{ scope.description }}</span>
              </li>
            </ul>
          </div>
          <p v-else>{{ $t("index.oauth.permissions_notice") }}</p>
          <p class="mt-2">{{ $t("index.oauth.no_account_delete_notice") }}</p>
          <p class="mt-2">
            {{ $t("index.oauth.redirect_notice") }}
            <bdi dir="ltr" class="break-all font-mono font-semibold text-foreground" data-testid="oauth-redirect-host">
              {{ redirectHost }}
            </bdi>
          </p>
        </div>

        <p v-if="sessionEmail" class="text-muted-foreground">
          {{ $t("index.oauth.signed_in_as") }}
          <bdi dir="ltr" class="break-all font-medium text-foreground">{{ sessionEmail }}</bdi>
        </p>
      </CardContent>
      <CardFooter class="flex flex-col gap-2">
        <Button
          class="w-full"
          type="button"
          :disabled="busy || noScopeSelected"
          data-testid="oauth-allow-button"
          @click="handleApprove"
        >
          <MdiLoading v-if="busy" class="animate-spin" />
          {{ $t("index.oauth.allow") }}
        </Button>
        <Button
          class="w-full"
          type="button"
          variant="outline"
          :disabled="busy"
          data-testid="oauth-cancel-button"
          @click="emit('deny')"
        >
          {{ $t("index.oauth.cancel") }}
        </Button>
        <Button
          v-write-guard
          type="button"
          variant="link"
          size="sm"
          :disabled="busy"
          data-testid="oauth-switch-account-button"
          @click="emit('switchAccount')"
        >
          {{ $t("index.oauth.switch_account") }}
        </Button>
      </CardFooter>
    </template>
  </Card>
</template>
