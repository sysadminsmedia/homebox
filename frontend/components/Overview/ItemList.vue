<script setup lang="ts" generic="Row extends { id: string; name: string }">
  import { Button } from "@/components/ui/button";

  const props = defineProps<{
    rows: Row[];
    /** Changes when the filters do, which puts the list back to one page. */
    resetKey: string;
  }>();

  // Thousands of rows at once would stall a phone.
  const PAGE_SIZE = 50;
  const limit = ref(PAGE_SIZE);
  watch(
    () => props.resetKey,
    () => (limit.value = PAGE_SIZE)
  );
  const shown = computed(() => props.rows.slice(0, limit.value));
</script>

<template>
  <div>
    <ul class="divide-y rounded-lg border bg-card text-card-foreground shadow">
      <li v-for="row in shown" :key="row.id">
        <NuxtLink :to="`/item/${row.id}`" class="flex min-h-14 items-center gap-3 px-4 py-2 hover:bg-accent">
          <slot :row="row" />
        </NuxtLink>
      </li>
    </ul>
    <Button v-if="rows.length > limit" class="mt-3 w-full" variant="outline" @click="limit += PAGE_SIZE">
      {{ $t("components.overview.show_more", { count: rows.length - limit }) }}
    </Button>
  </div>
</template>
