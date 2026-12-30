<script setup lang="ts">
  import MarkdownIt from "markdown-it";
  import { imgSize } from "@mdit/plugin-img-size";
  import DOMPurify from "dompurify";

  type Props = {
    source?: string | null;
  };

  const props = withDefaults(defineProps<Props>(), {
    source: null,
  });

  const md = new MarkdownIt({
    html: true,
    linkify: true,
    typographer: true,
  }).use(imgSize);

  const router = useRouter();
  const currentRoute = useRoute();

  const raw = computed(() => {
    const html = md.render(props.source || "").replace(/\n$/, ""); // remove trailing newline
    const body = DOMPurify.sanitize(html, { RETURN_DOM: true }) as HTMLElement;

    // The page has a <base> tag, so "#section" would point to the start page.
    // Add the current page to keep these links on it.
    const { path, query } = currentRoute;
    const page = router.resolve({ path, query }).href;
    body.querySelectorAll('a[href^="#"]').forEach(a => a.setAttribute("href", page + a.getAttribute("href")));

    return body.innerHTML;
  });
</script>

<template>
  <!-- eslint-disable-next-line vue/no-v-html -->
  <div class="markdown prose text-wrap break-words" v-html="raw" />
</template>

<style scoped>
  * {
    word-wrap: break-word; /*Fix for long words going out of emelent bounds and issue #407 */
    overflow-wrap: break-word; /*Fix for long words going out of emelent bounds and issue #407 */
  }
  .markdown {
    max-width: 100%;
    overflow: hidden; /*Fix for long words going out of emelent bounds and issue #407 */
  }
</style>
