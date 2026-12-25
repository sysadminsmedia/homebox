<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import OverviewItemList from "~/components/Overview/ItemList.vue";
  import { Badge } from "@/components/ui/badge";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { type InsuranceFilters, filterInsurance, insuranceSummary } from "~~/lib/overview/insurance";

  const { t } = useI18n();

  definePageMeta({
    middleware: ["auth"],
  });
  useHead({
    title: "HomeBox | " + t("menu.insurance"),
  });

  const { items, failed, money, load } = useCoverage();

  const filters = reactive<InsuranceFilters>({ tab: "all", q: "", sort: "desc" });
  const shown = computed(() => filterInsurance(items.value ?? [], filters));
  const summary = computed(() => insuranceSummary(items.value ?? []));

  const tabs = computed(() => [
    { id: "all" as const, label: t("insurance.tabs.all"), count: items.value?.length ?? 0 },
    { id: "insured" as const, label: t("insurance.tabs.insured"), count: summary.value.insuredCount },
    { id: "uninsured" as const, label: t("insurance.tabs.uninsured"), count: summary.value.uninsuredCount },
  ]);

  const cards = computed(() => [
    {
      id: "insured",
      label: t("insurance.cards.insured"),
      text: money.value(summary.value.insuredValue),
      hint: t("insurance.cards.items", { count: summary.value.insuredCount }),
    },
    {
      id: "uninsured",
      label: t("insurance.cards.uninsured"),
      text: money.value(summary.value.uninsuredValue),
      hint: t("insurance.cards.items", { count: summary.value.uninsuredCount }),
    },
    {
      id: "percent",
      label: t("insurance.cards.percent"),
      text: `${summary.value.percentInsured}%`,
      hint: t("insurance.cards.percent_hint"),
    },
  ]);
</script>

<template>
  <div>
    <BaseContainer class="flex flex-col gap-4">
      <BaseSectionHeader as="h1"> {{ $t("menu.insurance") }} </BaseSectionHeader>
      <p class="text-sm text-muted-foreground">{{ $t("insurance.intro") }}</p>

      <p v-if="failed" role="alert" class="text-sm text-destructive">
        {{ $t("insurance.load_failed") }}
        <Button size="sm" variant="outline" @click="load">{{ $t("components.overview.retry") }}</Button>
      </p>
      <p v-if="!items && !failed" class="text-sm">{{ $t("global.loading") }}</p>

      <template v-if="items">
        <section class="grid grid-cols-2 gap-2 md:grid-cols-3 md:gap-4">
          <div
            v-for="card in cards"
            :key="card.id"
            :data-testid="`insurance-card-${card.id}`"
            class="flex min-w-0 flex-col items-center rounded-lg bg-secondary p-3 text-center text-secondary-foreground shadow last:col-span-2 md:last:col-span-1"
          >
            <h2 class="text-sm font-medium">{{ card.label }}</h2>
            <span class="max-w-full break-words text-lg font-bold tabular-nums sm:text-2xl">{{ card.text }}</span>
            <span class="text-xs">{{ card.hint }}</span>
          </div>
        </section>

        <div class="flex flex-wrap gap-2">
          <Button
            v-for="tab in tabs"
            :key="tab.id"
            size="sm"
            :variant="filters.tab === tab.id ? 'default' : 'outline'"
            :aria-pressed="filters.tab === tab.id"
            @click="filters.tab = tab.id"
          >
            {{ tab.label }} ({{ tab.count }})
          </Button>
        </div>

        <div class="flex flex-wrap gap-2">
          <Input
            v-model="filters.q"
            type="search"
            class="w-full sm:w-64"
            :placeholder="$t('insurance.search')"
            :aria-label="$t('insurance.search')"
          />
          <Select v-model="filters.sort">
            <SelectTrigger class="w-full sm:w-52" :aria-label="$t('insurance.sort.label')">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="desc">{{ $t("insurance.sort.desc") }}</SelectItem>
              <SelectItem value="asc">{{ $t("insurance.sort.asc") }}</SelectItem>
              <SelectItem value="name">{{ $t("insurance.sort.name") }}</SelectItem>
            </SelectContent>
          </Select>
        </div>

        <p v-if="shown.length === 0" class="text-sm">{{ $t("items.no_results") }}</p>
        <OverviewItemList v-else :rows="shown" :reset-key="JSON.stringify(filters)">
          <template #default="{ row }">
            <span class="min-w-0 grow break-words font-medium">{{ row.name }}</span>
            <span class="flex shrink-0 flex-col items-end gap-1">
              <span v-if="row.value" class="text-sm tabular-nums">{{ money(row.value) }}</span>
              <Badge :variant="row.insured ? 'default' : 'outline'">
                {{ row.insured ? $t("global.insured") : $t("insurance.not_insured") }}
              </Badge>
            </span>
          </template>
        </OverviewItemList>
      </template>
    </BaseContainer>
  </div>
</template>
