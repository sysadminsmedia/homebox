<template>
  <!-- Toasts come from the global <Toaster> in app.vue; a second one here
       rendered every toast twice and duplicated the notifications landmark. -->
  <main class="pb-[env(safe-area-inset-bottom,0px)] pt-[env(safe-area-inset-top,0px)]">
    <slot />
  </main>
  <OfflineBanner />
</template>

<script lang="ts" setup>
  import OfflineBanner from "~/components/App/OfflineBanner.vue";
</script>
