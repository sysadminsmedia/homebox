<script setup lang="ts">
  import { useEventListener, useLocalStorage } from "@vueuse/core";
  import MdiRefresh from "~icons/mdi/refresh";
  import MdiCog from "~icons/mdi/cog";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { PROBES, type ProbeResult, runProbe } from "~~/lib/diagnostics/probe";
  import { type ServerNamePreference, serverDisplayName } from "~~/lib/overview/server-name";

  // Kept on this device only: it is about what a screenshot of it shows.
  const preference = useLocalStorage<ServerNamePreference>(
    "homebox/overview-server-name",
    { mode: "hostname", name: "" },
    { mergeDefaults: true }
  );
  const name = computed(() => serverDisplayName(preference.value, window.location.hostname));
  const editing = ref(false);

  const result = ref<ProbeResult | null>(null);
  const checking = ref(false);
  let latest = 0;

  async function check() {
    const attempt = ++latest;
    checking.value = true;
    // The first diagnostics probe is the status endpoint, past the service worker.
    const next = await runProbe(PROBES[0]!);
    // A slow earlier check must not overwrite a newer one.
    if (attempt !== latest) return;
    result.value = next;
    checking.value = false;
  }

  onMounted(check);
  onPageVisible(check);
  // shows its own "unreachable" state, so it never reports a failed refresh
  onPageRefresh(check);
  useEventListener(window, "online", check);
  useEventListener(window, "offline", check);
</script>

<template>
  <section class="rounded-lg border bg-card p-3 text-card-foreground shadow" data-testid="server-status">
    <div class="flex items-center gap-2">
      <div class="min-w-0 grow">
        <h2 class="truncate font-medium">{{ name }}</h2>
        <p class="flex items-center gap-2 text-sm" aria-live="polite">
          <span
            class="size-2 shrink-0 rounded-full"
            :class="!result || checking ? 'bg-muted-foreground' : result.passed ? 'bg-green-600' : 'bg-destructive'"
            aria-hidden="true"
          />
          <template v-if="!result || checking">{{ $t("home.server.checking") }}</template>
          <template v-else-if="result.passed">
            {{ $t("home.server.online") }} · {{ $t("home.server.latency", { ms: result.latencyMs }) }}
          </template>
          <template v-else>{{ $t("home.server.unreachable") }}</template>
        </p>
      </div>
      <Button size="icon" variant="outline" :disabled="checking" :aria-label="$t('home.server.refresh')" @click="check">
        <MdiRefresh aria-hidden="true" />
      </Button>
      <Button
        size="icon"
        variant="outline"
        :aria-label="$t('home.server.settings')"
        :aria-expanded="editing"
        @click="editing = !editing"
      >
        <MdiCog aria-hidden="true" />
      </Button>
    </div>
    <fieldset v-if="editing" class="mt-3 flex flex-col gap-2 border-t pt-3 text-sm">
      <legend class="sr-only">{{ $t("home.server.settings") }}</legend>
      <label v-for="mode in ['hostname', 'custom'] as const" :key="mode" class="flex min-h-8 items-center gap-2">
        <input v-model="preference.mode" type="radio" name="overview-server-name" :value="mode" />
        {{ $t(`home.server.${mode}`) }}
      </label>
      <Input
        v-if="preference.mode === 'custom'"
        v-model="preference.name"
        maxlength="60"
        :placeholder="$t('home.server.custom_placeholder')"
        :aria-label="$t('home.server.custom_placeholder')"
      />
    </fieldset>
  </section>
</template>
