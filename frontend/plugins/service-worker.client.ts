// Registers the service worker under the app base path. The PWA module can only
// register "/sw.js", because it needs the path at build time.
export default defineNuxtPlugin({
  name: "service-worker",
  setup() {
    if (import.meta.dev || !("serviceWorker" in navigator)) return;

    const workerPath = useAppBase() + "sw.js";

    // A new worker takes over right after an update. Reload then, so the page
    // does not keep running old code. The first install needs no reload, also
    // when a worker from "/" on the same host controls the page until then.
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
