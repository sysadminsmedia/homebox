<script setup lang="ts">
  // The boundary around the page, inside DialogProvider: a dialog left open over a crashed
  // page would otherwise reopen on retry and crash it again.
  import AppErrorBoundary from "~/components/App/ErrorBoundary.vue";
  import { useDialog } from "@/components/ui/dialog-provider";

  defineProps<{ resetKey?: string }>();

  const { closeDialog } = useDialog();
</script>

<template>
  <AppErrorBoundary :reset-key="resetKey" :before-reset="() => closeDialog()">
    <slot />
  </AppErrorBoundary>
</template>
