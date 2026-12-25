<template>
  <div
    v-if="kind"
    class="pointer-events-none absolute inset-0 z-30"
    :class="kind === 'match' ? 'box-finder-match' : 'box-finder-other'"
    data-testid="box-finder-flash"
    :data-kind="kind"
    aria-hidden="true"
  />
</template>

<script setup lang="ts">
  defineProps<{
    kind: "match" | "other" | null;
  }>();
</script>

<style scoped>
  .box-finder-match {
    box-shadow:
      inset 0 0 0 14px #22c55e,
      inset 0 0 90px 30px #22c55e;
    /* Three pulses over the 1.8 s it is shown. */
    animation: box-finder-pulse 0.6s ease-in-out 3;
  }

  .box-finder-other {
    box-shadow: inset 0 0 0 6px rgb(255 255 255 / 0.7);
  }

  @keyframes box-finder-pulse {
    0%,
    100% {
      opacity: 0.2;
    }
    50% {
      opacity: 1;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .box-finder-match {
      animation: none;
    }
  }
</style>
