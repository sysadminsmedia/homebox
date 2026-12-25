<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import MdiRefresh from "~icons/mdi/refresh";
  import { classifyPull, isRefreshableRoute, PULL_THRESHOLD } from "~~/lib/mobile/pull";
  import { useTagStore } from "~/stores/tags";
  import { useConnectivity } from "~~/composables/use-connectivity";
  import { useLocationStore } from "~~/stores/locations";
  import { useEntityTypeStore } from "~~/stores/entityTypes";

  const { t } = useI18n();
  const route = useRoute();
  const isMobile = useMediaQuery("(max-width: 767.98px)");
  const enabled = computed(() => isMobile.value && isRefreshableRoute(route.path));

  // what the shell itself shows on every page
  const tagStore = useTagStore();
  const locationStore = useLocationStore();
  const entityTypeStore = useEntityTypeStore();
  onPageRefresh(async () => unwrap(await tagStore.refresh()));
  onPageRefresh(async () => unwrap(await locationStore.refreshParents()));
  onPageRefresh(async () => unwrap(await locationStore.refreshChildren()));
  onPageRefresh(async () => unwrap(await locationStore.refreshTree()));
  onPageRefresh(async () => {
    // search reloads them itself, ahead of the search that needs them
    if (!route.path.startsWith("/search")) await entityTypeStore.refresh();
  });

  const { readOnly, retry } = useConnectivity();

  const distance = ref(0);
  const refreshing = ref(false);
  let start: { x: number; y: number } | null = null;
  let pulling = false;

  function reset() {
    start = null;
    pulling = false;
    distance.value = 0;
  }

  // Pulls start in the page itself. Menus, dialogs, drawers and the navigation
  // sheet are portalled outside <main>.
  function canStartOn(target: EventTarget | null) {
    if (!(target instanceof Element) || !target.closest("main") || window.scrollY > 0) {
      return false;
    }
    if (target.closest("input, textarea, select, canvas, .touch-none, [data-no-pull-refresh]")) {
      return false;
    }
    // a scrolled list or table scrolls back up first
    for (let el: Element | null = target; el && el !== document.body; el = el.parentElement) {
      if (el.scrollTop > 0) {
        return false;
      }
    }
    return true;
  }

  useEventListener(
    "touchstart",
    (event: TouchEvent) => {
      reset();
      const touch = event.touches[0];
      if (!enabled.value || refreshing.value || event.touches.length !== 1 || !touch || !canStartOn(event.target)) {
        return;
      }
      start = { x: touch.clientX, y: touch.clientY };
    },
    { passive: true }
  );

  useEventListener(
    "touchmove",
    (event: TouchEvent) => {
      const touch = event.touches[0];
      if (!start || !touch) {
        return;
      }
      if (event.touches.length !== 1 || window.scrollY > 0) {
        reset();
        return;
      }
      const state = classifyPull(touch.clientX - start.x, touch.clientY - start.y, pulling);
      if (state.kind === "cancelled") {
        reset();
      } else if (state.kind === "pulling") {
        pulling = true;
        distance.value = state.distance;
      }
    },
    { passive: true }
  );

  async function refresh() {
    refreshing.value = true;
    try {
      // Cut off, the reloads would be answered from the cache and pass for new.
      const reachable = !readOnly.value || (await retry()) === "online";
      if (!reachable || !(await runPageRefresh())) {
        toast.error(t("components.app.pull_to_refresh.failed"));
      }
    } finally {
      refreshing.value = false;
    }
  }

  useEventListener("touchend", () => {
    const released = distance.value;
    reset();
    if (enabled.value && released >= PULL_THRESHOLD) {
      void refresh();
    }
  });
  useEventListener("touchcancel", reset);

  // Where we handle the pull, keep the browser from reloading the page as well.
  watchEffect(() => {
    document.documentElement.classList.toggle("pull-refresh-route", enabled.value);
  });
  onUnmounted(() => document.documentElement.classList.remove("pull-refresh-route"));
</script>

<template>
  <div
    v-if="distance > 0 || refreshing"
    class="pointer-events-none fixed inset-x-0 top-[env(safe-area-inset-top,0px)] z-30 flex justify-center print:hidden"
    data-testid="pull-to-refresh"
  >
    <div
      class="flex size-10 items-center justify-center rounded-full border bg-background text-foreground shadow-md"
      :style="{
        transform: `translateY(${refreshing ? PULL_THRESHOLD : distance}px)`,
      }"
    >
      <MdiRefresh
        class="size-6"
        :class="{
          'animate-spin': refreshing,
          'opacity-50': !refreshing && distance < PULL_THRESHOLD,
        }"
        :style="refreshing ? undefined : { transform: `rotate(${distance * 3}deg)` }"
        aria-hidden="true"
      />
    </div>
  </div>
  <p class="sr-only" role="status">
    {{ refreshing ? $t("components.app.pull_to_refresh.refreshing") : "" }}
  </p>
</template>
