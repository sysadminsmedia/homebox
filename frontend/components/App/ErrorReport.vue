<script setup lang="ts">
  // The recovery screen for both the error boundary and error.vue. It must not depend on
  // anything the app sets up (dialogs, stores, a session): any of that may be what broke.
  import { Button } from "@/components/ui/button";
  import CopyReportButton from "~/components/App/CopyReportButton.vue";
  import { formatCrashReport, type CrashDetails } from "~~/lib/diagnostics/errors";
  import { PROBES, runProbe, safeVersion } from "~~/lib/diagnostics/probe";

  const props = defineProps<{
    details: CrashDetails;
    heading?: string;
  }>();

  const emit = defineEmits<{ retry: []; home: [] }>();

  const buildId = safeVersion(useRuntimeConfig().app.buildId);
  const server = ref("unknown");

  onMounted(async () => {
    const { server: found } = await runProbe(PROBES[0]!);
    if (found) server.value = `${found.version} (${found.commit})`;
  });

  const report = () => formatCrashReport(props.details, { app: buildId, server: server.value });
</script>

<template>
  <section class="mx-auto flex w-full max-w-xl flex-col gap-4 p-4 text-center" role="alert">
    <h1 class="text-3xl font-extrabold">{{ heading ?? $t("components.app.error_boundary.title") }}</h1>
    <p class="break-words">{{ details.message }}</p>

    <div class="flex flex-wrap justify-center gap-2">
      <Button type="button" @click="emit('retry')">{{ $t("components.app.error_boundary.retry") }}</Button>
      <Button type="button" variant="secondary" @click="emit('home')">{{ $t("global.return_home") }}</Button>
      <CopyReportButton :label="$t('components.app.error_boundary.copy')" :text="report" />
    </div>

    <details class="rounded-md border bg-background p-3 text-left text-sm">
      <summary class="cursor-pointer font-medium">{{ $t("components.app.error_boundary.details") }}</summary>
      <dl class="mt-2 space-y-2 break-all">
        <div>
          <dt class="font-medium">{{ $t("components.app.error_boundary.route") }}</dt>
          <dd>{{ details.route || $t("global.unknown") }}</dd>
        </div>
        <div v-if="details.components">
          <dt class="font-medium">{{ $t("components.app.error_boundary.component") }}</dt>
          <dd>{{ details.components }}</dd>
        </div>
        <div v-if="details.info">
          <dt class="font-medium">{{ $t("components.app.error_boundary.info") }}</dt>
          <dd>{{ details.info }}</dd>
        </div>
        <div>
          <dt class="font-medium">{{ $t("components.app.error_boundary.build") }}</dt>
          <dd>{{ buildId }} · {{ server }}</dd>
        </div>
        <div v-if="details.stack">
          <dt class="font-medium">{{ $t("components.app.error_boundary.stack") }}</dt>
          <dd>
            <pre class="max-h-64 overflow-auto whitespace-pre-wrap text-xs">{{ details.stack }}</pre>
          </dd>
        </div>
      </dl>
    </details>

    <NuxtLink to="/diagnostics" class="text-sm underline">{{ $t("diagnostics.title") }}</NuxtLink>
  </section>
</template>
