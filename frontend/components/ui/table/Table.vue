<script setup lang="ts">
import type { HTMLAttributes } from 'vue'
import { ref } from 'vue'
import { useResizeObserver } from '@vueuse/core'
import { cn } from '@/lib/utils'

const props = defineProps<{
  class?: HTMLAttributes['class']
}>()

// A table wider than its container scrolls horizontally. Keyboard users can
// only scroll it if the scroll container is focusable (WCAG 2.1.1), so make it
// focusable exactly when it overflows, without adding a tab stop otherwise.
const wrapper = ref<HTMLElement | null>(null)
const tableEl = ref<HTMLElement | null>(null)
const scrollable = ref(false)
// Watch both: the container (window resize) and the table (rows/columns change).
useResizeObserver([wrapper, tableEl], () => {
  const el = wrapper.value
  scrollable.value = !!el && el.scrollWidth > el.clientWidth
})
</script>

<template>
  <div
    ref="wrapper"
    class="relative w-full overflow-auto focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
    :tabindex="scrollable ? 0 : undefined"
  >
    <table ref="tableEl" :class="cn('w-full caption-bottom text-sm', props.class)">
      <slot />
    </table>
  </div>
</template>
