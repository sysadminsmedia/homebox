<script setup lang="ts">
  // The locations page is now the tree of everything
  definePageMeta({
    middleware: [
      "auth",
      to => {
        const { showItems: _, ...query } = to.query;
        return navigateTo({ path: "/tree", query }, { replace: true });
      },
    ],
  });
</script>

<template>
  <div></div>
</template>
