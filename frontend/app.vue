<template>
  <!-- Head tags and toasts sit outside the error boundary so they outlive a crash. -->
  <Html :lang="locale" :data-theme="theme || 'homebox'" />
  <Link rel="icon" type="image/svg" href="./favicon.svg" />
  <Link rel="apple-touch-icon" href="./apple-touch-icon.png" size="180x180" />
  <Link rel="mask-icon" href="./mask-icon.svg" color="#5b7f67" />
  <Meta name="theme-color" content="#5b7f67" />
  <Link rel="manifest" href="./manifest.webmanifest" />

  <ClientOnly>
    <Toaster class="pointer-events-auto" />
  </ClientOnly>

  <!-- The outer boundary covers the layout and its global dialogs. It is outside
       DialogProvider so that retrying also forgets which dialog was open.
       Keep `$route` here: `useRoute()` only updates once a new page has rendered. -->
  <AppErrorBoundary :reset-key="$route.fullPath">
    <DialogProvider>
      <NuxtLayout>
        <AppPageErrorBoundary :reset-key="$route.fullPath">
          <NuxtPage />
        </AppPageErrorBoundary>
      </NuxtLayout>
    </DialogProvider>
  </AppErrorBoundary>
</template>

<script lang="ts" setup>
  import { useI18n } from "vue-i18n";
  import AppErrorBoundary from "~/components/App/ErrorBoundary.vue";
  import AppPageErrorBoundary from "~/components/App/PageErrorBoundary.vue";
  import { DialogProvider } from "@/components/ui/dialog-provider";
  import { Toaster } from "@/components/ui/sonner";

  const { theme } = useTheme();

  const { locale } = useI18n();

  useViewPreferencesSync();
</script>
