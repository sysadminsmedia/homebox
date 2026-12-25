<script setup lang="ts">
  import type { PDFDocumentProxy } from "pdfjs-dist";
  import { useElementSize } from "@vueuse/core";
  import { openPdf, type OpenPdf } from "~/lib/pdf/load";
  import { Button } from "@/components/ui/button";
  import PdfPage from "~/components/Item/PdfPage.vue";
  import MdiLoading from "~icons/mdi/loading";
  import MdiMagnifyMinusOutline from "~icons/mdi/magnify-minus-outline";
  import MdiMagnifyPlusOutline from "~icons/mdi/magnify-plus-outline";

  const ZOOM_STEPS = [0.5, 0.75, 1, 1.25, 1.5, 2, 3, 4];

  const props = defineProps<{ src: string }>();

  const runtimeConfig = useRuntimeConfig();

  const scroller = ref<HTMLDivElement | null>(null);
  const { width: scrollerWidth } = useElementSize(scroller);

  const pdf = shallowRef<PDFDocumentProxy>();
  const failure = ref<"load_failed" | "password_protected">();
  const firstPageRatio = ref(Math.SQRT2);
  const zoom = ref(1);

  const pageWidth = computed(() => Math.floor(scrollerWidth.value * zoom.value));

  function step(direction: 1 | -1) {
    const next = ZOOM_STEPS[ZOOM_STEPS.indexOf(zoom.value) + direction];
    if (next) zoom.value = next;
  }

  let opened: OpenPdf | undefined;
  let closed = false;

  onMounted(async () => {
    try {
      opened = await openPdf(props.src, runtimeConfig.app.baseURL);
      if (closed) {
        await opened.destroy();
        return;
      }

      opened.task.onPassword = () => {
        failure.value = "password_protected";
        opened?.destroy();
      };

      const document = await opened.task.promise;
      const { width, height } = (await document.getPage(1)).getViewport({
        scale: 1,
      });
      if (closed) return;

      firstPageRatio.value = height / width;
      pdf.value = document;
    } catch (error) {
      if (closed || failure.value) return;
      console.error("failed to open PDF", error);
      failure.value = "load_failed";
    }
  });

  onBeforeUnmount(() => {
    closed = true;
    opened?.destroy();
  });
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col gap-2">
    <div v-if="pdf" class="flex items-center justify-center gap-2 text-sm">
      <Button
        variant="outline"
        size="icon"
        :disabled="zoom === ZOOM_STEPS[0]"
        :aria-label="$t('components.item.pdf_viewer.zoom_out')"
        @click="step(-1)"
      >
        <MdiMagnifyMinusOutline aria-hidden="true" />
      </Button>
      <span class="w-14 text-center tabular-nums">{{ Math.round(zoom * 100) }}%</span>
      <Button
        variant="outline"
        size="icon"
        :disabled="zoom === ZOOM_STEPS.at(-1)"
        :aria-label="$t('components.item.pdf_viewer.zoom_in')"
        @click="step(1)"
      >
        <MdiMagnifyPlusOutline aria-hidden="true" />
      </Button>
      <span class="ml-2 text-foreground/70">
        {{ $t("components.item.pdf_viewer.page_count", { count: pdf.numPages }) }}
      </span>
    </div>

    <!--
      tabindex lets keyboard users scroll the pages. The vertical scrollbar is always there so
      that pages arriving does not narrow them, which would draw them all a second time.
    -->
    <div ref="scroller" tabindex="0" class="min-h-0 flex-1 overflow-x-auto overflow-y-scroll rounded bg-muted">
      <p v-if="failure" role="alert" class="p-6 text-center">
        {{ $t(`components.item.pdf_viewer.${failure}`) }}
      </p>
      <div v-else-if="!pdf || pageWidth === 0" role="status" class="flex justify-center p-6">
        <MdiLoading class="size-8 animate-spin" aria-hidden="true" />
        <span class="sr-only">{{ $t("global.loading") }}</span>
      </div>
      <!-- w-max lets a zoomed page scroll sideways without clipping its left edge -->
      <div v-else class="flex w-max min-w-full flex-col gap-2">
        <PdfPage
          v-for="page in pdf.numPages"
          :key="page"
          :document="pdf"
          :page-number="page"
          :width="pageWidth"
          :scroller="scroller"
          :fallback-ratio="firstPageRatio"
        />
      </div>
    </div>
  </div>
</template>
