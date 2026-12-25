<script setup lang="ts">
  // Deliberately without the auth middleware and the app layout: both call the API and
  // redirect on failure, which is exactly when this page is needed.
  import { useI18n } from "vue-i18n";
  import { Badge } from "@/components/ui/badge";
  import { Button } from "@/components/ui/button";
  import { Switch } from "@/components/ui/switch";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import CopyReportButton from "~/components/App/CopyReportButton.vue";
  import { apiLog } from "~~/lib/diagnostics/api-log";
  import { buildReport, PROBES, runProbe, type ProbeResult } from "~~/lib/diagnostics/probe";
  import MdiLoading from "~icons/mdi/loading";
  import MdiArrowLeft from "~icons/mdi/arrow-left";

  definePageMeta({ layout: "empty" });

  const { t } = useI18n();
  useHead({ title: computed(() => `HomeBox | ${t("diagnostics.title")}`) });

  const prefs = useViewPreferences();
  const buildId = useRuntimeConfig().app.buildId;

  const results = shallowRef<ProbeResult[]>([]);
  const running = ref(false);
  const probeKeys = Object.fromEntries(PROBES.map(p => [p.key, `diagnostics.probes.${p.key}`]));

  async function run() {
    running.value = true;
    results.value = [];
    const headers: Record<string, string> = {};
    if (prefs.value.collectionId) headers["X-Tenant"] = prefs.value.collectionId;
    try {
      results.value = await Promise.all(PROBES.map(probe => runProbe(probe, { headers })));
    } finally {
      running.value = false;
    }
  }

  const report = () =>
    buildReport(results.value, apiLog.entries.value, {
      appUrl: window.location.origin + useAppBase(),
      buildId,
      userAgent: navigator.userAgent,
      online: navigator.onLine,
      serviceWorker: !!navigator.serviceWorker?.controller,
    });

  const entries = computed(() => apiLog.entries.value);
  const loggingEnabled = computed({
    get: () => apiLog.enabled.value,
    set: value => apiLog.setEnabled(value),
  });

  const time = (timestamp: number) => new Date(timestamp).toLocaleTimeString();
</script>

<template>
  <BaseContainer class="flex flex-col gap-4">
    <NuxtLink to="/" class="flex items-center gap-1 self-start text-sm underline">
      <MdiArrowLeft aria-hidden="true" />
      {{ $t("diagnostics.back") }}
    </NuxtLink>

    <BaseCard plain-title>
      <template #title>
        <BaseSectionHeader as="h1">
          <span>{{ $t("diagnostics.title") }}</span>
          <template #description>{{ $t("diagnostics.subtitle") }}</template>
        </BaseSectionHeader>
      </template>

      <div class="flex flex-col gap-3 border-t-2 p-4">
        <div class="flex flex-wrap gap-2">
          <Button type="button" :disabled="running" @click="run">
            <MdiLoading v-if="running" class="mr-2 animate-spin" aria-hidden="true" />
            {{ running ? $t("diagnostics.running") : $t("diagnostics.run") }}
          </Button>
          <CopyReportButton :label="$t('diagnostics.copy_report')" :text="report" />
        </div>
        <p class="text-sm text-muted-foreground">{{ $t("diagnostics.report_note") }}</p>

        <ul class="flex flex-col gap-2" aria-live="polite">
          <li v-for="result in results" :key="result.key" class="rounded-md border p-3">
            <div class="flex items-center justify-between gap-2">
              <h2 class="font-medium">{{ $t(probeKeys[result.key]!) }}</h2>
              <Badge :variant="result.passed ? 'default' : 'destructive'">
                {{ result.passed ? $t("diagnostics.pass") : $t("diagnostics.fail") }}
              </Badge>
            </div>
            <p class="break-all font-mono text-xs text-muted-foreground">GET {{ result.path }}</p>
            <p class="text-sm">
              {{ result.status === null ? $t("diagnostics.no_response") : `HTTP ${result.status}` }}
              · {{ result.latencyMs }} ms
            </p>
            <p class="text-sm">{{ $t(`diagnostics.guidance.${result.category}`) }}</p>
            <details v-if="result.detail" class="mt-1 text-sm">
              <summary class="cursor-pointer">{{ $t("global.details") }}</summary>
              <pre class="mt-1 whitespace-pre-wrap break-all text-xs">{{ result.detail }}</pre>
            </details>
          </li>
        </ul>
      </div>
    </BaseCard>

    <BaseCard plain-title>
      <template #title>
        <BaseSectionHeader>
          <span>{{ $t("diagnostics.log.title") }}</span>
          <template #description>{{ $t("diagnostics.log.description") }}</template>
        </BaseSectionHeader>
      </template>

      <div class="flex flex-col gap-3 border-t-2 p-4">
        <div class="flex items-center justify-between gap-3">
          <label for="api-log-enabled" class="text-sm font-medium">{{ $t("diagnostics.log.enable") }}</label>
          <Switch id="api-log-enabled" v-model="loggingEnabled" />
        </div>
        <Button
          type="button"
          variant="secondary"
          size="sm"
          class="self-start"
          :disabled="entries.length === 0"
          @click="apiLog.clear()"
        >
          {{ $t("diagnostics.log.clear") }}
        </Button>
        <p v-if="entries.length === 0" class="text-sm text-muted-foreground">{{ $t("diagnostics.log.empty") }}</p>
        <ul v-else class="divide-y rounded-md border">
          <li v-for="entry in entries" :key="entry.id">
            <details class="p-2 text-sm">
              <summary class="cursor-pointer break-all">
                <span class="font-mono" :class="{ 'text-destructive': entry.outcome !== 'ok' }">
                  {{ entry.status ?? "—" }} {{ entry.method }} {{ entry.path }}
                </span>
              </summary>
              <p class="mt-1 text-muted-foreground">
                {{ time(entry.timestamp) }} · {{ entry.durationMs }} ms ·
                {{ $t(`diagnostics.log.outcome.${entry.outcome}`) }}
              </p>
              <pre v-if="entry.error" class="mt-1 whitespace-pre-wrap break-all text-xs">{{ entry.error }}</pre>
            </details>
          </li>
        </ul>
      </div>
    </BaseCard>
  </BaseContainer>
</template>
