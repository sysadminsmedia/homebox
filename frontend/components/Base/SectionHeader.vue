<template>
  <div class="pb-3">
    <CardTitle :as="as ?? 'h2'" class="flex items-center">
      <slot />
    </CardTitle>
    <slot name="subtitle" />
    <CardDescription v-if="$slots.description">
      <slot name="description" />
    </CardDescription>
    <div v-if="$slots.after">
      <slot name="after" />
    </div>
  </div>
</template>

<script lang="ts" setup>
  import { CardDescription, CardTitle } from "@/components/ui/card";

  defineProps<{
    /** Heading element (default h2); use "h1" when this is the page title. */
    as?: "h1" | "h2" | "h3" | "h4" | "h5" | "h6";
  }>();
</script>
