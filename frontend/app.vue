<template>
  <!-- Head tags and toasts sit outside the error boundary so they outlive a crash. -->
  <Html :lang="locale" :data-theme="theme || 'homebox'" />
  <Link rel="icon" type="image/svg" href="./favicon.svg" />
  <Link rel="apple-touch-icon" href="./apple-touch-icon.png" sizes="180x180" />
  <Link rel="mask-icon" href="./mask-icon.svg" color="#5b7f67" />
  <Meta name="theme-color" :content="themeColor" />
  <Link rel="manifest" href="./manifest.webmanifest" />

  <ClientOnly>
    <Toaster class="pointer-events-auto" />
  </ClientOnly>

  <!-- The outer boundary covers the layout and its global dialogs. It is outside
       DialogProvider so that retrying also forgets which dialog was open.
       Keep `$route` here: `useRoute()` only updates once a new page has rendered. -->
  <AppErrorBoundary :reset-key="$route.fullPath" outside-layout>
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
  import { hslTripletToHex } from "~~/lib/theme";

  const { theme } = useTheme();

  // The browser / PWA status bar takes the header's colour in the active theme.
  const themeColor = ref("#5b7f67");
  function updateThemeColor() {
    const header = getComputedStyle(document.documentElement).getPropertyValue("--secondary");
    themeColor.value = hslTripletToHex(header) ?? themeColor.value;
  }
  onMounted(() => nextTick(updateThemeColor));
  // "post" runs after useTheme's watcher has put the new theme on <html>
  watch(theme, () => nextTick(updateThemeColor), { flush: "post" });

  const { locale } = useI18n();

  useViewPreferencesSync();
</script>
