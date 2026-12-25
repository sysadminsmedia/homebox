<script setup lang="ts">
  import { ALPHABET } from "~/lib/alphabet";

  defineProps<{
    /** Letters with entries; others are dimmed. All are lit when omitted. */
    available?: Set<string>;
  }>();

  const emit = defineEmits<{ (e: "jump", letter: string): void }>();

  const rail = ref<HTMLElement | null>(null);
  const scrubbing = ref<string | null>(null);

  function letterAt(event: PointerEvent): string {
    const rect = rail.value!.getBoundingClientRect();
    const index = Math.floor(((event.clientY - rect.top) / rect.height) * ALPHABET.length);
    return ALPHABET[Math.max(0, Math.min(ALPHABET.length - 1, index))]!;
  }

  function move(event: PointerEvent) {
    const letter = letterAt(event);
    if (letter === scrubbing.value) return;
    scrubbing.value = letter;
  }

  function start(event: PointerEvent) {
    rail.value!.setPointerCapture(event.pointerId);
    scrubbing.value = null;
    move(event);
  }

  function drag(event: PointerEvent) {
    if (scrubbing.value !== null) move(event);
  }

  function finish() {
    if (scrubbing.value !== null) emit("jump", scrubbing.value);
    scrubbing.value = null;
  }

  // Keyboard and assistive technology click without a pointer (detail 0).
  function click(event: MouseEvent, letter: string) {
    if (event.detail === 0) emit("jump", letter);
  }
</script>

<template>
  <nav
    ref="rail"
    :aria-label="$t('components.global.alphabet_rail.label')"
    class="fixed right-0 top-1/2 z-30 flex h-[min(30rem,70dvh)] w-6 -translate-y-1/2 touch-none select-none flex-col rounded-l-md border bg-background/90 md:hidden"
    @pointerdown="start"
    @pointermove="drag"
    @pointerup="finish"
    @pointercancel="scrubbing = null"
  >
    <button
      v-for="letter in ALPHABET"
      :key="letter"
      type="button"
      class="min-h-0 flex-1 text-[10px] font-semibold leading-none"
      :class="available && !available.has(letter) ? 'text-muted-foreground/40' : 'text-foreground'"
      :aria-label="$t('components.global.alphabet_rail.jump_to', { letter })"
      @click="click($event, letter)"
    >
      {{ letter }}
    </button>
    <div
      v-if="scrubbing"
      aria-hidden="true"
      class="pointer-events-none absolute right-10 top-1/2 flex size-14 -translate-y-1/2 items-center justify-center rounded-full bg-primary text-2xl font-bold text-primary-foreground"
    >
      {{ scrubbing }}
    </div>
  </nav>
</template>
