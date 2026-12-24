<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import OverviewItemList from "~/components/Overview/ItemList.vue";
  import DateTime from "~/components/global/DateTime.vue";
  import { Badge } from "@/components/ui/badge";
  import { Button } from "@/components/ui/button";
  import { WARRANTY_KINDS, type WarrantyKind, type WarrantyRow, groupWarranties } from "~~/lib/overview/warranty";

  const { t } = useI18n();

  definePageMeta({
    middleware: ["auth"],
  });
  useHead({
    title: "HomeBox | " + t("menu.warranties"),
  });

  const { items, failed, today, load } = useCoverage();

  const WINDOWS = [30, 90] as const;
  const windowDays = ref<(typeof WINDOWS)[number]>(90);
  const tab = ref<WarrantyKind>("expiring");

  const groups = computed(() => groupWarranties(items.value ?? [], today.value, windowDays.value));
  const rows = computed(() =>
    groups.value[tab.value].map(row => ({
      ...row,
      id: row.item.id,
      name: row.item.name,
    }))
  );

  function status(row: WarrantyRow) {
    if (row.days === null) return t("warranty_overview.lifetime");
    if (row.days === 0) return t("warranty_overview.today");
    if (row.days < 0) return t("warranty_overview.expired_ago", { days: -row.days });
    return t("warranty_overview.days_left", { days: row.days });
  }

  const variants = {
    expiring: "default",
    active: "secondary",
    lifetime: "secondary",
    expired: "destructive",
  } as const;
</script>

<template>
  <div>
    <BaseContainer class="flex flex-col gap-4">
      <BaseSectionHeader as="h1">
        {{ $t("menu.warranties") }}
      </BaseSectionHeader>

      <p v-if="failed" role="alert" class="text-sm text-destructive">
        {{ $t("warranty_overview.load_failed") }}
        <Button size="sm" variant="outline" @click="load">{{ $t("components.overview.retry") }}</Button>
      </p>
      <p v-if="!items && !failed" class="text-sm">{{ $t("global.loading") }}</p>

      <template v-if="items">
        <div class="grid grid-cols-2 gap-2 md:grid-cols-4">
          <button
            v-for="kind in WARRANTY_KINDS"
            :key="kind"
            type="button"
            :data-testid="`warranty-tab-${kind}`"
            :aria-pressed="tab === kind"
            class="flex min-w-0 flex-col items-center rounded-lg border-2 bg-secondary p-3 text-center text-secondary-foreground shadow"
            :class="tab === kind ? 'border-primary' : 'border-transparent'"
            @click="tab = kind"
          >
            <span class="text-sm font-medium">{{ $t(`warranty_overview.tabs.${kind}`) }}</span>
            <span class="text-2xl font-bold tabular-nums">{{ groups[kind].length }}</span>
          </button>
        </div>

        <div class="flex flex-wrap items-center gap-2 text-sm">
          <span>{{ $t("warranty_overview.window") }}</span>
          <Button
            v-for="days in WINDOWS"
            :key="days"
            size="sm"
            :variant="windowDays === days ? 'default' : 'outline'"
            :aria-pressed="windowDays === days"
            @click="windowDays = days"
          >
            {{ $t("warranty_overview.window_days", { days }) }}
          </Button>
        </div>

        <h2 class="text-lg font-medium">
          {{ $t(`warranty_overview.tabs.${tab}`) }}
        </h2>
        <p v-if="rows.length === 0" class="text-sm">
          {{ $t("warranty_overview.empty") }}
        </p>
        <OverviewItemList v-else :rows="rows" :reset-key="`${tab}-${windowDays}`">
          <template #default="{ row }">
            <span class="flex min-w-0 grow flex-col">
              <span class="break-words font-medium">{{ row.name }}</span>
              <span v-if="row.kind !== 'lifetime'" class="text-sm text-muted-foreground">
                <DateTime :date="row.expires" format="human" datetime-type="date" />
              </span>
            </span>
            <Badge class="shrink-0" :variant="variants[row.kind]">{{ status(row) }}</Badge>
          </template>
        </OverviewItemList>
      </template>
    </BaseContainer>
  </div>
</template>
