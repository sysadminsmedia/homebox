<script setup lang="ts">
  import type { PDFDocumentProxy, RenderTask } from "pdfjs-dist";
  import { useIntersectionObserver } from "@vueuse/core";

  // iOS Safari refuses to draw on canvases larger than this.
  const MAX_CANVAS_PIXELS = 16_777_216;

  const props = defineProps<{
    document: PDFDocumentProxy;
    pageNumber: number;
    /** CSS width to show the page at. */
    width: number;
    /** height / width assumed until this page has been read. */
    fallbackRatio: number;
    /** The element the pages scroll inside. */
    scroller: HTMLElement | null;
  }>();

  const holder = ref<HTMLDivElement | null>(null);
  const ratio = ref<number>();
  const visible = ref(false);

  let renderTask: RenderTask | undefined;
  // Bumped whenever an in-flight render stops being wanted.
  let generation = 0;

  function discard() {
    generation++;
    renderTask?.cancel();
    renderTask = undefined;
  }

  function release() {
    discard();
    const canvas = holder.value?.querySelector("canvas");
    if (canvas) {
      // Zeroing the size frees the backing store without waiting for GC.
      canvas.width = canvas.height = 0;
      canvas.remove();
    }
  }

  async function render() {
    discard();
    const mine = generation;

    try {
      const page = await props.document.getPage(props.pageNumber);
      if (mine !== generation || !holder.value) return;

      const natural = page.getViewport({ scale: 1 });
      ratio.value = natural.height / natural.width;

      const cssScale = props.width / natural.width;
      const scale = Math.min(
        cssScale * (window.devicePixelRatio || 1),
        Math.sqrt(MAX_CANVAS_PIXELS / (natural.width * natural.height))
      );
      const viewport = page.getViewport({ scale });

      // Drawn off-screen so the old picture stays up until the new one is ready.
      const canvas = window.document.createElement("canvas");
      canvas.width = Math.floor(viewport.width);
      canvas.height = Math.floor(viewport.height);
      canvas.className = "size-full";

      renderTask = page.render({ canvas, viewport });
      await renderTask.promise;
      if (mine !== generation) return;

      holder.value?.replaceChildren(canvas);
    } catch (error) {
      // Cancelled renders, and pages of a document that has since been closed.
      if (mine === generation) {
        console.error(`failed to render PDF page ${props.pageNumber}`, error);
      }
    }
  }

  useIntersectionObserver(
    holder,
    entries => {
      visible.value = entries.at(-1)?.isIntersecting ?? false;
    },
    // Render a little ahead of the scroll position. The margin only reaches past the
    // scroller's edges when the scroller itself is the root.
    { root: () => props.scroller, rootMargin: "500px" }
  );

  watch(
    () => [visible.value, props.width] as const,
    ([isVisible]) => {
      if (isVisible && props.width > 0) {
        render();
      } else {
        release();
      }
    }
  );

  onBeforeUnmount(release);
</script>

<template>
  <div
    ref="holder"
    data-testid="pdf-page"
    class="mx-auto shrink-0 bg-white shadow"
    :style="{
      width: `${width}px`,
      height: `${width * (ratio ?? fallbackRatio)}px`,
    }"
  />
</template>
