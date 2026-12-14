<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Card } from "@/components/ui/card";
  import { Button, ButtonGroup } from "@/components/ui/button";
  import MdiAccountMultiple from "~icons/mdi/account-multiple";
  import MdiShieldAccount from "~icons/mdi/shield-account";
  import { Permission, usePermissions } from "~/composables/use-permissions";

  const { t } = useI18n();
  const route = useRoute();
  const { hasGlobal } = usePermissions();

  const tabs = computed(() =>
    [
      {
        id: "users",
        label: t("admin.tabs.users"),
        to: "/admin/users",
        icon: MdiAccountMultiple,
        show: hasGlobal(Permission.UsersView),
      },
      {
        id: "roles",
        label: t("admin.tabs.roles"),
        to: "/admin/roles",
        icon: MdiShieldAccount,
        show: true,
      },
    ].filter(tab => tab.show)
  );
</script>

<template>
  <section>
    <Card class="p-3">
      <h1 class="text-2xl">{{ $t("admin.title") }}</h1>
      <p class="text-sm text-muted-foreground">{{ $t("admin.subtitle") }}</p>
    </Card>
    <div class="my-3 flex flex-wrap items-center justify-between gap-2">
      <ButtonGroup>
        <Button
          v-for="tab in tabs"
          :key="tab.id"
          as-child
          :variant="route.path === tab.to ? 'default' : 'outline'"
          size="sm"
        >
          <NuxtLink :to="tab.to" class="flex items-center gap-2">
            <component :is="tab.icon" class="size-4" />
            <span>{{ tab.label }}</span>
          </NuxtLink>
        </Button>
      </ButtonGroup>
      <div id="admin-header-actions" class="ml-auto flex items-center gap-1" />
    </div>
  </section>
</template>
