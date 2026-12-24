<script setup lang="ts">
  import MdiWrench from "~icons/mdi/wrench";
  import MdiCalendarClock from "~icons/mdi/calendar-clock";
  import MdiShieldCheck from "~icons/mdi/shield-check";

  const links = [
    { to: "/maintenance", label: "menu.maintenance", icon: MdiWrench },
    { to: "/warranties", label: "menu.warranties", icon: MdiCalendarClock },
    { to: "/insurance", label: "menu.insurance", icon: MdiShieldCheck },
  ];
</script>

<template>
  <nav :aria-label="$t('home.quick_links')" class="grid grid-cols-3 gap-2">
    <NuxtLink
      v-for="link in links"
      :key="link.to"
      :to="link.to"
      :data-testid="`quick-link-${link.to.slice(1)}`"
      class="flex min-h-14 min-w-0 flex-col items-center justify-center gap-1 rounded-lg border bg-card p-2 text-center text-xs font-medium text-card-foreground shadow hover:bg-accent sm:flex-row sm:text-sm"
    >
      <component :is="link.icon" class="size-5 shrink-0 text-primary" aria-hidden="true" />
      <span class="max-w-full break-words">{{ $t(link.label) }}</span>
    </NuxtLink>
  </nav>
</template>
