<script setup lang="ts">
  import type { HTMLAttributes } from "vue";
  import { cn } from "@/lib/utils";

  const props = defineProps<{
    class?: HTMLAttributes["class"];
    href?: string;
    compact?: boolean;
    /**
     * Keep the cell clickable for pointer users, but take its link out of the
     * tab order and the accessibility tree (the content itself stays readable).
     * Use when another cell in the row already links to the same place, so
     * keyboard and screen reader users get one link per row.
     */
    linkHidden?: boolean;
    /**
     * Read before the cell content inside the link, for screen readers only.
     * Gives the row's one link a name when its cell has no text of its own.
     */
    linkLabel?: string;
  }>();
</script>

<template>
  <td :class="cn('p-0 align-middle relative', props.class)">
    <!-- Hidden link: the content stays a normal cell (screen readers read it),
         and an empty link covers it so pointer users can still click anywhere. -->
    <template v-if="props.href && props.linkHidden">
      <div :class="cn('flex size-full min-h-0 min-w-0 items-center', props.compact ? 'p-0' : 'p-4')">
        <slot />
      </div>
      <NuxtLink :to="props.href" class="absolute inset-0" tabindex="-1" aria-hidden="true" />
    </template>
    <NuxtLink
      v-else-if="props.href"
      :to="props.href"
      class="block size-full"
      :class="props.compact ? 'p-0' : 'p-4'"
      style="min-width: 100%; min-height: 100%; display: flex; align-items: stretch"
    >
      <span class="flex min-h-0 min-w-0 flex-1 items-center">
        <span v-if="props.linkLabel" class="sr-only">{{ props.linkLabel }} </span>
        <slot />
      </span>
    </NuxtLink>
    <template v-else>
      <div
        :class="
          cn(
            'flex size-full min-h-0 min-w-0 items-center [&:has([role=checkbox])]:pr-0',
            props.compact ? 'justify-center p-0' : 'p-4'
          )
        "
      >
        <slot />
      </div>
    </template>
  </td>
</template>
