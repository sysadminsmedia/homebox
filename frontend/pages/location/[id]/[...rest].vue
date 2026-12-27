<script setup lang="ts">
  import { legacyEntityRoute } from "~/lib/entities";

  // Old links, including printed QR codes, end up here
  definePageMeta({
    middleware: ["auth", to => navigateTo(legacyEntityRoute(to), { replace: true })],
  });
</script>

<template>
  <div></div>
</template>
