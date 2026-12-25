<template>
  <div
    v-if="readOnly"
    class="fixed inset-x-0 bottom-0 z-40 flex flex-col items-center justify-center gap-2 border-t bg-secondary px-4 pb-[calc(0.5rem+env(safe-area-inset-bottom))] pt-2 text-center text-secondary-foreground shadow-md sm:flex-row sm:text-left"
    role="status"
    data-offline-banner
    data-testid="offline-banner"
  >
    <p id="offline-banner-text" class="text-sm">
      <span class="font-semibold">{{ $t("offline.banner") }}</span>
      <span class="block text-xs">
        {{ status === "offline" ? $t("offline.no_network") : $t("offline.unreachable") }}
      </span>
    </p>
    <Button size="sm" :disabled="checking" @click="check">
      {{ checking ? $t("offline.retrying") : $t("offline.retry") }}
    </Button>
  </div>
</template>

<script setup lang="ts">
  import { Button } from "~/components/ui/button";
  import { useConnectivity } from "~~/composables/use-connectivity";

  const { status, readOnly, retry } = useConnectivity();
  const checking = ref(false);

  // Keeps the end of the page scrollable above the fixed bar.
  useHead({ bodyAttrs: { class: computed(() => (readOnly.value ? "pb-28 sm:pb-20" : "")) } });

  async function check() {
    checking.value = true;
    try {
      await retry();
    } finally {
      checking.value = false;
    }
  }
</script>
