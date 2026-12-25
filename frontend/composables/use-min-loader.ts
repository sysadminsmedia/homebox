import { computed, ref, type WritableComputedRef } from "vue";

export function useMinLoader(ms = 500): WritableComputedRef<boolean> {
  const loading = ref(false);
  let startedAt = 0;
  let hideTimer: ReturnType<typeof setTimeout> | null = null;

  const minLoading = computed({
    get: () => loading.value,
    set: value => {
      if (value) {
        if (hideTimer) {
          clearTimeout(hideTimer);
          hideTimer = null;
        }
        if (!loading.value) {
          startedAt = Date.now();
        }
        loading.value = true;
        return;
      }

      if (!loading.value) return;

      const remaining = ms - (Date.now() - startedAt);
      if (remaining <= 0) {
        loading.value = false;
      } else if (!hideTimer) {
        hideTimer = setTimeout(() => {
          hideTimer = null;
          loading.value = false;
        }, remaining);
      }
    },
  });
  return minLoading;
}
