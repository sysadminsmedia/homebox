<script setup lang="ts">
  import ErrorReport from "~/components/App/ErrorReport.vue";
  import { useErrorBoundary } from "~/composables/use-error-boundary";

  const props = defineProps<{
    resetKey?: string;
    beforeReset?: () => void;
    /** The fallback renders outside every layout, so it pads the safe areas itself. */
    outsideLayout?: boolean;
  }>();

  const router = useRouter();
  const base = useAppBase();

  // A modal that dies while open leaves the page scroll-locked and ignoring taps, and the
  // dialog library still counts it as open, so a later dialog would freeze the page again.
  // Only a reload clears that.
  let stuck = false;

  const { crash, reset } = useErrorBoundary({
    resetKey: () => props.resetKey,
    beforeReset: () => {
      if (stuck) window.location.reload();
      else props.beforeReset?.();
    },
    route: () => router.currentRoute.value.fullPath,
  });

  watch(crash, async value => {
    if (!value) return;
    await nextTick();
    if (document.body.style.pointerEvents !== "none") return;
    stuck = true;
    // Unlock enough for the buttons below to work.
    document.body.style.pointerEvents = "";
    document.body.style.overflow = "";
    document.querySelectorAll("body > [aria-hidden]").forEach(el => el.removeAttribute("aria-hidden"));
  });

  async function returnHome() {
    if (stuck) {
      window.location.assign(base);
      return;
    }
    await navigateTo("/");
    // Going "home" can land on the route already shown, which changes no reset key.
    reset();
  }
</script>

<template>
  <ErrorReport
    v-if="crash"
    :details="crash"
    :class="{
      'pb-[calc(1rem+env(safe-area-inset-bottom,0px))] pt-[calc(1rem+env(safe-area-inset-top,0px))]': outsideLayout,
    }"
    @retry="reset"
    @home="returnHome"
  />
  <slot v-else />
</template>
