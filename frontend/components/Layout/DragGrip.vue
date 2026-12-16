<script setup lang="ts">
  // A handle drawn on the plan for dragging: a square with a two-headed arrow to resize (it turns with its rack, so
  // the arrow shows which way the sides go), a circle with a curved arrow to turn, or a circle with a trash can to remove. Its lines stay two pixels thick
  // on screen however the plan is scaled. Listeners and data attributes given to it go on its outer group.
  defineProps<{ kind: "resize" | "turn" | "trash"; cx: number; cy: number; size: number }>();

  const RESIZE = "M-.45 -.45L.45 .45M.45 0V.45H0M-.45 0V-.45H0";
  const TRASH = "M-.38 -.22H.38M-.14 -.22V-.4H.14V-.22M-.28 -.22L-.2 .42H.2L.28 -.22M-.08 -.05V.25M.08 -.05V.25";
  const TURN = "M.5 .05A.5 .5 0 1 1 .05 -.5M-.15 -.72L.08 -.5L-.15 -.28";
</script>

<template>
  <g
    :transform="`translate(${cx} ${cy})`"
    :class="kind === 'resize' ? 'cursor-nwse-resize' : kind === 'trash' ? 'cursor-pointer' : 'cursor-grab'"
  >
    <rect
      v-if="kind === 'resize'"
      :x="-size / 2"
      :y="-size / 2"
      :width="size"
      :height="size"
      rx="2"
      class="fill-background stroke-foreground"
      stroke-width="2"
      vector-effect="non-scaling-stroke"
    />
    <circle
      v-else
      :r="size / 2"
      :class="kind === 'trash' ? 'fill-background stroke-destructive' : 'fill-background stroke-foreground'"
      stroke-width="2"
      vector-effect="non-scaling-stroke"
    />
    <path
      :d="kind === 'resize' ? RESIZE : kind === 'trash' ? TRASH : TURN"
      :transform="`scale(${size * 0.62})`"
      :class="
        kind === 'trash'
          ? 'pointer-events-none fill-none stroke-destructive'
          : 'pointer-events-none fill-none stroke-foreground'
      "
      stroke-width="2"
      stroke-linecap="round"
      stroke-linejoin="round"
      vector-effect="non-scaling-stroke"
    />
  </g>
</template>
