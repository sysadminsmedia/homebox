// The PWA module can only register "/sw.js", because it needs the path at build time.
export default defineNuxtPlugin({
  name: "service-worker",
  setup() {
    if (import.meta.dev || !("serviceWorker" in navigator)) return;

    const workerPath = useAppBase() + "sw.js";

    // Reload after an update so the page does not run old code. Skip it on the first
    // install, also when an old worker from "/" still controls the page.
    const controller = navigator.serviceWorker.controller;
    let controlled = controller?.scriptURL === new URL(workerPath, window.location.origin).href;
    navigator.serviceWorker.addEventListener("controllerchange", () => {
      if (controlled) window.location.reload();
      controlled = true;
    });

    navigator.serviceWorker.register(workerPath, { scope: useAppBase() }).catch(err => {
      console.error("service worker registration failed", err);
    });
  },
});
