<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { useDebounceFn } from "@vueuse/core";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import ValueBreakdown from "~/components/Value/Breakdown.vue";
  import ValueHistory from "~/components/Value/History.vue";
  import ValueItemTable from "~/components/Value/ItemTable.vue";
  import { ServerEvent, onServerEvent } from "@/composables/use-server-events";
  import type { ValueReport } from "~~/lib/api/types/data-contracts";
  import {
    type Filters,
    buildIndex,
    filterItems,
    groupByLocation,
    groupByTag,
    summarize,
    toCsv,
    treeOptions,
  } from "~~/lib/value/model";

  const { t } = useI18n();

  definePageMeta({
    middleware: ["auth"],
  });
  useHead({
    title: "HomeBox | " + t("menu.value"),
  });

  const PAGE_SIZE = 25;
  // Reka's SelectItem refuses an empty value, so "all" needs a stand-in.
  const ALL = "all";

  const api = useUserApi();
  const report = shallowRef<ValueReport | null>(null);
  const failed = ref(false);
  const money = shallowRef<(value: number) => string>(value => String(value));

  let latest = 0;

  /** Says how this attempt went; "superseded" when a newer one took over. */
  async function load(): Promise<"ok" | "failed" | "superseded"> {
    const attempt = ++latest;
    // Not awaited: a failure to format must not stop the report. It is asked for
    // on every load so that a retry picks up the currency too.
    useFormatCurrency().then(
      format => (money.value = format),
      () => {}
    );
    try {
      const { data, error } = await api.value.get();
      // A slow earlier load must not overwrite a newer one.
      if (attempt !== latest) return "superseded";
      failed.value = !!error;
      if (!error) report.value = data;
      return error ? "failed" : "ok";
    } catch {
      // The request itself rejects when the server cannot be reached.
      if (attempt !== latest) return "superseded";
      failed.value = true;
      return "failed";
    }
  }

  onMounted(load);
  onPageRefresh(async () => {
    if ((await load()) === "failed") throw new Error("failed to reload the value report");
  });

  // A bulk revaluation sends many events; one reload after them is enough.
  const reload = useDebounceFn(load, 5000);
  onServerEvent(ServerEvent.EntityMutation, reload);
  onServerEvent(ServerEvent.TagMutation, reload);

  const defaults: Filters = { q: "", scope: "all", locationId: "", tagId: "", sort: "desc" };
  const filters = reactive<Filters>({ ...defaults });
  const page = ref(1);

  const index = computed(() => (report.value ? buildIndex(report.value) : null));
  const shown = computed(() => (index.value ? filterItems(index.value, filters) : []));
  const all = computed(() => (index.value ? summarize(index.value, index.value.items) : null));
  const filtered = computed(() => (index.value ? summarize(index.value, shown.value) : null));

  const pages = computed(() => Math.max(1, Math.ceil(shown.value.length / PAGE_SIZE)));
  const current = computed(() => Math.min(page.value, pages.value));
  const rows = computed(() => shown.value.slice((current.value - 1) * PAGE_SIZE, current.value * PAGE_SIZE));
  watch(filters, () => (page.value = 1));

  // Drop a filter whose location or tag has since been deleted.
  watch(index, value => {
    if (!value) return;
    if (filters.locationId && !value.locations.has(filters.locationId)) filters.locationId = "";
    if (filters.tagId && !value.tags.has(filters.tagId)) filters.tagId = "";
  });

  const locationOptions = computed(() => (index.value ? treeOptions(index.value.locations) : []));
  const tagOptions = computed(() => (index.value ? treeOptions(index.value.tags) : []));

  const selectModel = (key: "locationId" | "tagId") =>
    computed({
      get: () => filters[key] || ALL,
      set: value => (filters[key] = value === ALL ? "" : value),
    });
  const locationModel = selectModel("locationId");
  const tagModel = selectModel("tagId");

  const locationGroups = computed(() =>
    index.value ? groupByLocation(index.value, shown.value, filters.locationId) : []
  );
  const tagGroups = computed(() => (index.value ? groupByTag(index.value, shown.value, filters.tagId) : []));

  const locationUp = () => (filters.locationId = index.value?.locations.get(filters.locationId)?.parentId ?? "");
  const tagUp = () => (filters.tagId = index.value?.tags.get(filters.tagId)?.parentId ?? "");

  const cards = computed(() => {
    const totals = all.value;
    if (!totals) return [];
    return [
      {
        id: "total",
        label: t("value.cards.total"),
        text: money.value(totals.total),
        hint: t("value.cards.total_hint"),
      },
      {
        id: "household",
        label: t("value.cards.household"),
        text: money.value(totals.household),
        hint: t("value.cards.household_hint"),
      },
      {
        id: "vehicles",
        label: t("value.cards.vehicles"),
        text: money.value(totals.vehicles),
        hint: t("value.cards.vehicles_hint"),
      },
      {
        id: "count",
        label: t("value.cards.count"),
        text: String(totals.count),
        hint: t("value.cards.valued", { valued: totals.valued, count: totals.count }),
      },
    ];
  });

  const appBase = useAppBase();

  function exportCsv() {
    if (!index.value) return;
    const csv = toCsv(index.value, shown.value, new URL(appBase, window.location.origin).toString());
    const url = URL.createObjectURL(new Blob([csv], { type: "text/csv" }));
    const link = document.createElement("a");
    link.href = url;
    link.download = "homebox-valuations.csv";
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
</script>

<template>
  <div>
    <BaseContainer class="flex flex-col gap-4">
      <BaseSectionHeader as="h1"> {{ $t("menu.value") }} </BaseSectionHeader>
      <p class="text-sm text-muted-foreground">{{ $t("value.intro") }}</p>

      <p v-if="failed" role="alert" class="text-sm text-destructive">
        {{ $t("value.load_failed") }}
        <Button size="sm" variant="outline" @click="load">{{ $t("value.retry") }}</Button>
      </p>
      <p v-if="!report && !failed" class="text-sm">{{ $t("global.loading") }}</p>

      <template v-if="report && index">
        <section class="grid grid-cols-2 gap-2 md:grid-cols-4 md:gap-4">
          <div
            v-for="card in cards"
            :key="card.id"
            :data-testid="`value-card-${card.id}`"
            class="flex flex-col items-center rounded-lg bg-secondary p-3 text-center text-secondary-foreground shadow"
          >
            <h2 class="text-sm font-medium">{{ card.label }}</h2>
            <span class="text-2xl font-bold tabular-nums">{{ card.text }}</span>
            <span class="text-xs">{{ card.hint }}</span>
          </div>
        </section>

        <section class="rounded-lg border bg-card p-4 text-card-foreground shadow">
          <h2 class="mb-3 text-lg font-medium">{{ $t("value.inventory") }}</h2>
          <p v-if="report.items.length === 0" class="text-sm">{{ $t("value.empty") }}</p>
          <template v-else>
            <p v-if="all?.valued === 0" class="mb-3 text-sm">{{ $t("value.no_estimates") }}</p>
            <div class="mb-3 flex flex-wrap items-center gap-2">
              <Input v-model="filters.q" type="search" class="w-full sm:w-56" :placeholder="$t('value.search')" />
              <Select v-model="filters.scope">
                <SelectTrigger class="w-full sm:w-44" :aria-label="$t('value.filters.scope')">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{{ $t("value.filters.all_assets") }}</SelectItem>
                  <SelectItem value="household">{{ $t("value.filters.household_only") }}</SelectItem>
                  <SelectItem value="vehicles">{{ $t("value.filters.vehicles_only") }}</SelectItem>
                </SelectContent>
              </Select>
              <Select v-model="locationModel">
                <SelectTrigger class="w-full sm:w-52" :aria-label="$t('value.table.location')">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem :value="ALL">{{ $t("value.filters.all_locations") }}</SelectItem>
                  <SelectItem v-for="o in locationOptions" :key="o.id" :value="o.id">
                    <span :style="{ paddingLeft: `${o.depth}rem` }">{{ o.name }}</span>
                  </SelectItem>
                </SelectContent>
              </Select>
              <Select v-model="tagModel">
                <SelectTrigger class="w-full sm:w-52" :aria-label="$t('value.table.tags')">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem :value="ALL">{{ $t("value.filters.all_tags") }}</SelectItem>
                  <SelectItem v-for="o in tagOptions" :key="o.id" :value="o.id">
                    <span :style="{ paddingLeft: `${o.depth}rem` }">{{ o.name }}</span>
                  </SelectItem>
                </SelectContent>
              </Select>
              <Select v-model="filters.sort">
                <SelectTrigger class="w-full sm:w-52" :aria-label="$t('value.filters.sort')">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="desc">{{ $t("value.filters.sort_desc") }}</SelectItem>
                  <SelectItem value="asc">{{ $t("value.filters.sort_asc") }}</SelectItem>
                  <SelectItem value="name">{{ $t("value.filters.sort_name") }}</SelectItem>
                  <SelectItem value="date">{{ $t("value.filters.sort_date") }}</SelectItem>
                </SelectContent>
              </Select>
              <Button variant="outline" @click="Object.assign(filters, defaults)">{{ $t("value.clear") }}</Button>
              <Button @click="exportCsv">{{ $t("value.export") }}</Button>
            </div>
            <p class="mb-2 text-sm" aria-live="polite">
              {{ $t("value.filtered_value") }} <strong>{{ money(filtered?.total ?? 0) }}</strong> ·
              {{ $t("value.records", { count: shown.length }) }}
            </p>

            <p v-if="shown.length === 0" class="text-sm">{{ $t("value.no_match") }}</p>
            <ValueItemTable v-else :index="index" :items="rows" :money="money" @tag="filters.tagId = $event" />

            <div v-if="pages > 1" class="mt-3 flex items-center justify-end gap-2 text-sm">
              <span class="mr-auto">{{ $t("value.page_of", { page: current, pages }) }}</span>
              <Button size="sm" variant="outline" :disabled="current === 1" @click="page = current - 1">
                {{ $t("value.previous") }}
              </Button>
              <Button size="sm" variant="outline" :disabled="current === pages" @click="page = current + 1">
                {{ $t("value.next") }}
              </Button>
            </div>
          </template>
        </section>

        <section v-if="report.items.length > 0" class="grid gap-4 lg:grid-cols-2">
          <ValueBreakdown
            :title="$t('value.by_location')"
            :hint="$t('value.location_hint')"
            :empty-label="$t('value.no_location')"
            :groups="locationGroups"
            :can-go-up="!!filters.locationId"
            :up-label="$t('value.parent_location')"
            :money="money"
            @select="filters.locationId = $event"
            @up="locationUp"
          />
          <ValueBreakdown
            :title="$t('value.by_tag')"
            :hint="$t('value.tag_hint')"
            :empty-label="$t('value.untagged')"
            :groups="tagGroups"
            :can-go-up="!!filters.tagId"
            :up-label="$t('value.parent_tag')"
            :money="money"
            @select="filters.tagId = $event"
            @up="tagUp"
          />
        </section>

        <ValueHistory :history="report.history" :money="money" />
      </template>
    </BaseContainer>
  </div>
</template>
