<script setup lang="ts">
  import type { NuxtError } from "#app";
  import ErrorReport from "~/components/App/ErrorReport.vue";
  import { describeCrash } from "~~/lib/diagnostics/errors";

  const props = defineProps({
    error: {
      type: Object as () => NuxtError,
      required: true,
    },
  });

  console.log(props.error);

  const details = computed(() =>
    describeCrash(props.error, { route: window.location.pathname + window.location.search })
  );

  // A full reload: whatever failed during startup only runs again that way.
  const retry = () => window.location.reload();
  // A plain link would change the URL and leave this error page showing.
  const goHome = () => clearError({ redirect: "/" });
</script>

<template>
  <main
    class="grid min-h-screen w-full place-items-center pb-[env(safe-area-inset-bottom,0px)] pt-[env(safe-area-inset-top,0px)]"
  >
    <ErrorReport :details="details" :heading="`${error.statusCode}`" @retry="retry" @home="goHome" />
  </main>
</template>
