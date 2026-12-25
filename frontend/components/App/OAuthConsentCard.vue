<script setup lang="ts">
  import MdiShieldCheck from "~icons/mdi/shield-check";
  import MdiAlertCircle from "~icons/mdi/alert-circle";
  import MdiLoading from "~icons/mdi/loading";
  import { Card, CardContent, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
  import { Button } from "@/components/ui/button";
  import type { OAuthScopeItem } from "~/lib/api/public";

  defineProps<{
    clientName?: string;
    redirectHost?: string;
    scopes?: OAuthScopeItem[];
    sessionEmail?: string;
    errorMessage?: string;
    busy?: boolean;
  }>();

  const emit = defineEmits<{
    approve: [];
    deny: [];
    switchAccount: [];
    backHome: [];
  }>();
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
          <div v-if="scopes && scopes.length > 0" class="mb-2" data-testid="oauth-scopes-list">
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
        <Button class="w-full" type="button" :disabled="busy" data-testid="oauth-allow-button" @click="emit('approve')">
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
