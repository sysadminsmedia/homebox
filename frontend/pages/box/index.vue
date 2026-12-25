<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import BaseContainer from "@/components/Base/Container.vue";
  import { Button } from "@/components/ui/button";
  import ItemViewSelectable from "~/components/Item/View/Selectable.vue";
  import MdiLoading from "~icons/mdi/loading";
  import type { EntitySummary } from "~~/lib/api/types/data-contracts";
  import { findBoxEntities, findByCodes } from "~~/lib/box-code/match";
  import { boxCandidates } from "~~/lib/box-code/scan";

  definePageMeta({
    middleware: ["auth"],
  });

  const route = useRoute();
  const api = useUserApi();
  const { t } = useI18n();
  const { rules, mode } = useBoxSettings();

  const queryValue = (value: unknown) => (typeof value === "string" ? value : "");
  /** A label as scanned, or a box code picked on a detail page. */
  const scan = computed(() => queryValue(route.query.scan));
  const format = computed(() => queryValue(route.query.format) || undefined);
  /** What the label or link says before the server is asked. */
  const requested = computed(() => {
    const code = queryValue(route.query.code);
    if (code) return [code];
    return scan.value ? boxCandidates(scan.value, rules.value) : [];
  });

  const items = ref<EntitySummary[]>([]);
  // A raw match names its box by what is stored, not by what the label reads as.
  const matched = ref<string[]>([]);
  const title = computed(() =>
    t("box_code.box.title", { code: (matched.value.length ? matched.value : requested.value).join(", ") })
  );
  const loading = ref(true);
  const failed = ref(false);
  let request = 0;
  // A lookup can outlast the visit; its match must not pull the user back.
  let left = false;
  onBeforeRouteLeave(() => {
    left = true;
  });

  async function lookup(): Promise<{ found: EntitySummary[]; codes: string[] }> {
    if (scan.value) {
      const match = await findBoxEntities(
        api.items,
        { raw: scan.value, codes: requested.value, format: format.value },
        mode.value
      );
      return { found: match.entries, codes: match.codes };
    }
    return { found: await findByCodes(api.items, requested.value), codes: [] };
  }

  async function load(openSingle: boolean) {
    const mine = ++request;
    loading.value = true;
    failed.value = false;
    matched.value = [];
    let found: EntitySummary[] = [];
    let codes: string[] = [];
    try {
      ({ found, codes } = await lookup());
    } catch (error) {
      console.error(error);
      if (mine === request) failed.value = true;
    }
    if (mine !== request || left) return;
    items.value = found;
    matched.value = codes;
    loading.value = false;

    const [only] = found;
    if (openSingle && scan.value && found.length === 1 && only) {
      await navigateTo(`/${only.entityType?.isLocation ? "location" : "item"}/${only.id}`, { replace: true });
    }
  }

  // Pull-to-refresh: what is listed stays until the new answer arrives, and it never navigates.
  onPageRefresh(async () => {
    const mine = ++request;
    const nothingLoaded = loading.value || failed.value;
    let result: Awaited<ReturnType<typeof lookup>>;
    try {
      result = await lookup();
    } catch (error) {
      if (mine !== request || left) return;
      loading.value = false;
      failed.value = nothingLoaded;
      throw error;
    }
    if (mine !== request || left) return;
    items.value = result.found;
    matched.value = result.codes;
    loading.value = false;
    failed.value = false;
  });

  watch(
    () => [route.query.scan, route.query.format, route.query.code],
    () => load(true),
    { immediate: true }
  );
</script>

<template>
  <BaseContainer class="flex flex-col gap-4">
    <Title>{{ title }}</Title>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h1 class="break-all text-2xl font-semibold">{{ title }}</h1>
      <NuxtLink to="/box/labels">
        <Button variant="outline" size="sm">{{ t("box_code.labels.title") }}</Button>
      </NuxtLink>
    </div>

    <div v-if="loading" class="flex justify-center py-8">
      <MdiLoading class="size-8 animate-spin" :aria-label="t('global.loading')" />
    </div>
    <p v-else-if="failed" role="alert" class="text-destructive">{{ t("box_code.scan.lookup_failed") }}</p>
    <p v-else-if="!items.length" class="text-muted-foreground">{{ t("box_code.box.empty") }}</p>
    <ItemViewSelectable v-else :items="items" @refresh="load(false)" />
  </BaseContainer>
</template>
