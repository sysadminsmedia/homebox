import { onErrorCaptured, shallowRef, watch } from "vue";
import { componentChain, describeCrash, isRenderCrash, type CrashDetails } from "../lib/diagnostics/errors";

export type ErrorBoundaryOptions = {
  /** When this changes, usually the route, a caught error is dropped. */
  resetKey?: () => unknown;
  /** Runs before the content is rebuilt, e.g. to close the dialog that crashed. */
  beforeReset?: () => void;
  route?: () => string;
};

/**
 * Keeps a rendering crash below this component from taking the app down. While `crash` is
 * set the caller shows a fallback in place of its content; `reset` rebuilds the content.
 */
export function useErrorBoundary(options: ErrorBoundaryOptions = {}) {
  const crash = shallowRef<CrashDetails | null>(null);

  function reset() {
    // Without a crash there is nothing to rebuild; remounting would lose page state.
    if (!crash.value) return;
    try {
      options.beforeReset?.();
    } catch (e) {
      console.error(e);
    }
    crash.value = null;
  }

  onErrorCaptured((error, instance, info) => {
    // Fatal errors belong to Nuxt's error page.
    if (!isRenderCrash(info) || (error as { fatal?: boolean })?.fatal) return;

    console.error(error);
    // Tearing down a half-built page often throws again; the first error is the cause.
    crash.value ??= describeCrash(error, {
      info,
      components: componentChain(instance),
      route: options.route?.(),
    });
    return false;
  });

  watch(() => options.resetKey?.(), reset);

  return { crash, reset };
}
