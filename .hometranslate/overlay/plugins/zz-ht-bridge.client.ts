/* eslint-disable */
// Homebox's side of the preview bridge: where its i18n and router live, and how
// to open one of its dialogs.
import { toast } from "vue-sonner";
import { connectPreview } from "~/lib/ht-bridge";

export default defineNuxtPlugin(nuxtApp => {
  // Dialogs are controlled through a context provided near the top of the app.
  function dialogs(vnode: any = (nuxtApp.vueApp as any)._container?._vnode): any {
    if (!vnode) return;
    const c = vnode.component;
    if (c) {
      for (const s of Object.getOwnPropertySymbols(c.provides)) {
        if (c.provides[s]?.openDialog) return c.provides[s];
      }
      return dialogs(c.subTree ?? null);
    }
    if (vnode.suspense) return dialogs(vnode.suspense.activeBranch ?? null);
    if (Array.isArray(vnode.children)) {
      for (const child of vnode.children) {
        const hit = child && typeof child === "object" && dialogs(child);
        if (hit) return hit;
      }
    }
  }

  // Messages only shown after something happens (a save, a failure, a delete) are
  // shown through Homebox's own toast and confirmation box on request.
  const sample = (key: string) => {
    const g = (nuxtApp as any).$i18nGlobal;
    const names = String(g.tm(key)).matchAll(/\{\s*(\w+)/g);
    return g.t(key, Object.fromEntries([...names].map(m => [m[1], m[1] === "count" ? 3 : m[1]])));
  };

  nuxtApp.hook("app:mounted", () =>
    connectPreview({
      i18n: (nuxtApp as any).$i18nGlobal,
      router: useRouter(),
      reset: () => {
        dialogs()?.closeDialog();
        toast.dismiss();
        const confirm = useConfirm();
        if (confirm.isRevealed?.value) confirm.cancel(false);
      },
      actions: {
        openDialog: (id: string, params?: unknown) => dialogs()?.openDialog(id, params ? { params } : undefined),
        toast: (key: string) => {
          const show = /fail|error|invalid|cannot|could_not|no_/.test(key) ? toast.error : toast.success;
          show(sample(key), { duration: Infinity });
        },
        confirm: (key: string) => void useConfirm().open(sample(key)),
      },
    })
  );
});
