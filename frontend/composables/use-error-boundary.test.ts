import { createRenderer, defineComponent, h, nextTick, onMounted, ref, type Component } from "@vue/runtime-core";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { useErrorBoundary, type ErrorBoundaryOptions } from "./use-error-boundary";

// A renderer over plain objects: enough to mount components without a DOM.
type Node = { text: string; children: Node[]; parent: Node | null };
const node = (text = ""): Node => ({ text, children: [], parent: null });
const detach = (child: Node) => {
  const siblings = child.parent?.children;
  if (siblings) siblings.splice(siblings.indexOf(child), 1);
  child.parent = null;
};
const { createApp } = createRenderer<Node, Node>({
  createElement: () => node(),
  createText: text => node(text),
  createComment: () => node(),
  setText: (n, text) => void (n.text = text),
  setElementText: (n, text) => void (n.text = text),
  insert: (child, parent, anchor) => {
    detach(child);
    child.parent = parent;
    const at = anchor ? parent.children.indexOf(anchor) : -1;
    parent.children.splice(at === -1 ? parent.children.length : at, 0, child);
  },
  remove: detach,
  patchProp: () => {},
  parentNode: n => n.parent,
  nextSibling: n => n.parent?.children[n.parent.children.indexOf(n) + 1] ?? null,
});

const textOf = (n: Node): string => n.text + n.children.map(textOf).join("");

function mount(child: Component, options: ErrorBoundaryOptions = {}) {
  let boundary!: ReturnType<typeof useErrorBoundary>;
  const Boundary = defineComponent({
    setup(_, { slots }) {
      boundary = useErrorBoundary(options);
      return () => (boundary.crash.value ? h("div", "fallback") : slots.default?.());
    },
  });
  const root = node();
  const app = createApp({ render: () => h(Boundary, null, { default: () => h(child) }) });
  // Errors the boundary lets through end up here, as they would in the real app.
  const passedOn: unknown[] = [];
  app.config.errorHandler = error => void passedOn.push(error);
  app.mount(root);
  return { boundary, passedOn, text: () => textOf(root) };
}

beforeEach(() => {
  vi.spyOn(console, "error").mockImplementation(() => {});
  vi.spyOn(console, "warn").mockImplementation(() => {});
});
afterEach(() => vi.restoreAllMocks());

function flaky(state: { broken: boolean; mounts: number }) {
  return defineComponent({
    __name: "Flaky",
    setup() {
      state.mounts++;
      return () => {
        if (state.broken) throw new Error("render boom");
        return h("div", "content");
      };
    },
  });
}

describe("useErrorBoundary", () => {
  test("shows the fallback for a crash and recovers on reset", async () => {
    const state = { broken: true, mounts: 0 };
    const beforeReset = vi.fn();
    const view = mount(flaky(state), { beforeReset, route: () => "/items?q=secret" });
    await nextTick();

    expect(view.text()).toBe("fallback");
    expect(view.boundary.crash.value).toMatchObject({
      message: "render boom",
      route: "/items?q=[redacted]",
    });
    expect(view.boundary.crash.value?.components).toContain("Flaky");

    state.broken = false;
    view.boundary.reset();
    await nextTick();

    expect(beforeReset).toHaveBeenCalledOnce();
    expect(view.text()).toBe("content");
  });

  test("still recovers when beforeReset throws", async () => {
    const state = { broken: true, mounts: 0 };
    const view = mount(flaky(state), {
      beforeReset: () => {
        throw new Error("close failed");
      },
    });
    await nextTick();
    state.broken = false;
    view.boundary.reset();
    await nextTick();
    expect(view.text()).toBe("content");
  });

  test("recovers when the reset key changes", async () => {
    const path = ref("/a");
    const state = { broken: true, mounts: 0 };
    const view = mount(flaky(state), { resetKey: () => path.value });
    await nextTick();
    expect(view.text()).toBe("fallback");

    state.broken = false;
    path.value = "/b";
    await nextTick();
    expect(view.text()).toBe("content");
  });

  test("leaves a healthy child alone when the reset key changes", async () => {
    const path = ref("/a");
    const state = { broken: false, mounts: 0 };
    mount(flaky(state), { resetKey: () => path.value });
    path.value = "/b";
    await nextTick();
    expect(state.mounts).toBe(1);
  });

  test("keeps the page when an async onMounted rejects", async () => {
    const Page = defineComponent({
      setup() {
        onMounted(async () => {
          throw new Error("offline");
        });
        return () => h("div", "content");
      },
    });
    const view = mount(Page);
    await new Promise(resolve => setTimeout(resolve, 10));
    expect(view.boundary.crash.value).toBeNull();
    expect(view.text()).toBe("content");
    expect(view.passedOn).toHaveLength(1);
  });
});
