<script setup lang="ts">
  import ErrorReport from "~/components/App/ErrorReport.vue";
  import { useErrorBoundary } from "~/composables/use-error-boundary";

  const props = defineProps<{
    resetKey?: string;
    beforeReset?: () => void;
  }>();

  const router = useRouter();
  const { crash, reset } = useErrorBoundary({
    resetKey: () => props.resetKey,
    beforeReset: () => props.beforeReset?.(),
    route: () => router.currentRoute.value.fullPath,
  });

  async function returnHome() {
    await navigateTo("/");
    // Going "home" can land on the route already shown, which changes no reset key.
    reset();
  }
</script>

<template>
  <ErrorReport v-if="crash" :details="crash" @retry="reset" @home="returnHome" />
  <slot v-else />
</template>
