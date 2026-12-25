import { watch } from "vue";
import { toast } from "@/components/ui/sonner";
import { useConnectivity } from "~~/composables/use-connectivity";

const cleanups = new WeakMap<HTMLElement, () => void>();
const BLOCKED_EVENTS = ["pointerdown", "mousedown", "click", "keydown"] as const;

/**
 * `v-write-guard` marks a control that changes data. While HomeBox is read-only it
 * is announced as disabled and does nothing but say why. It stays focusable, so
 * the reason can be reached, which a natively disabled control would not allow.
 * `v-write-guard="false"` leaves the control alone. It may also wrap the control,
 * for components that cannot take a directive themselves.
 */
export default defineNuxtPlugin(nuxtApp => {
  const t = (key: string) => (nuxtApp.$i18nGlobal as { t: (k: string) => string }).t(key);

  nuxtApp.vueApp.directive<HTMLElement, boolean | undefined>("write-guard", {
    mounted(el, binding) {
      if (binding.value === false) return;
      const { readOnly } = useConnectivity();
      const selector = "button, a, input";
      const control = el.matches(selector) ? el : (el.querySelector<HTMLElement>(selector) ?? el);

      const block = (event: Event) => {
        if (!readOnly.value) return;
        // The keys that press a button or open a menu.
        if (event instanceof KeyboardEvent && !["Enter", " ", "ArrowDown"].includes(event.key)) return;
        event.preventDefault();
        // Capture listeners run first, so this also keeps the component's own from running.
        event.stopImmediatePropagation();
        if (event.type === "click") {
          toast.error(t("offline.write_blocked"), { id: "offline-read-only" });
        }
      };
      BLOCKED_EVENTS.forEach(type => el.addEventListener(type, block, true));

      let marked = false;
      const stop = watch(
        readOnly,
        value => {
          if (value) {
            marked = true;
            control.setAttribute("aria-disabled", "true");
            control.setAttribute("aria-describedby", "offline-banner-text");
            control.setAttribute("data-read-only", "");
            control.setAttribute("title", t("offline.control_hint"));
          } else if (marked) {
            marked = false;
            ["aria-disabled", "aria-describedby", "data-read-only", "title"].forEach(a => control.removeAttribute(a));
          }
        },
        { immediate: true }
      );

      cleanups.set(el, () => {
        stop();
        BLOCKED_EVENTS.forEach(type => el.removeEventListener(type, block, true));
      });
    },
    unmounted(el) {
      cleanups.get(el)?.();
    },
  });
});
