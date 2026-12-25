<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import { Badge } from "@/components/ui/badge";
  import { Button } from "@/components/ui/button";
  import MdiArrowLeft from "~icons/mdi/arrow-left";
  import type { IndexCounts, SearchIndexProgress } from "@/lib/api/classes/stats";

  definePageMeta({ middleware: ["auth"] });
  const { t } = useI18n();
  useHead({ title: computed(() => "HomeBox | " + t("search_index.title")) });

  const api = useUserApi();
  const prefs = useViewPreferences();
  const progress = shallowRef<SearchIndexProgress | null>(null);
  const loading = ref(false);
  const failed = ref(false);
  const checked = ref<Date | null>(null);
  let generation = 0;
  let timer: ReturnType<typeof setInterval> | undefined;

  async function refresh() {
    if (loading.value) {
      return;
    }
    const attempt = ++generation;
    loading.value = true;
    try {
      const { data, error } = await api.stats.searchIndex();
      if (attempt !== generation) {
        return;
      }
      failed.value = !!error || !data;
      if (!failed.value && data) {
        progress.value = data;
        checked.value = new Date();
      }
    } catch {
      if (attempt === generation) {
        failed.value = true;
      }
    } finally {
      if (attempt === generation) {
        loading.value = false;
      }
    }
  }

  watch(
    () => prefs.value.collectionId,
    () => {
      generation++;
      progress.value = null;
      checked.value = null;
      failed.value = false;
      loading.value = false;
      void refresh();
    }
  );

  onMounted(() => {
    void refresh();
    timer = setInterval(() => void refresh(), 5000);
  });
  onBeforeUnmount(() => {
    generation++;
    clearInterval(timer);
  });

  const processed = (counts: IndexCounts) => counts.indexed + counts.noSignal;
  const percent = (counts: IndexCounts) => (counts.total ? (processed(counts) / counts.total) * 100 : 100);
  const sections = computed(() =>
    progress.value
      ? [
          { key: "text", counts: progress.value.text },
          { key: "photo", counts: progress.value.photos },
        ]
      : []
  );
</script>

<template>
  <BaseContainer class="flex flex-col gap-4">
    <NuxtLink to="/collection/tools" class="flex items-center gap-1 self-start text-sm underline">
      <MdiArrowLeft aria-hidden="true" />
      {{ $t("search_index.back") }}
    </NuxtLink>
    <BaseSectionHeader as="h1">
      <span>{{ $t("search_index.title") }}</span>
      <template #description>{{ $t("search_index.subtitle") }}</template>
    </BaseSectionHeader>
    <div class="flex flex-wrap items-center gap-3">
      <Button variant="outline" :disabled="loading" @click="refresh">{{ $t("search_index.refresh") }}</Button>
      <span v-if="checked" class="text-sm text-muted-foreground">
        {{
          $t("search_index.last_checked", {
            time: checked.toLocaleTimeString(),
          })
        }}
      </span>
    </div>
    <p class="text-sm text-muted-foreground">
      {{ $t("search_index.auto_refresh") }}
    </p>
    <p v-if="failed" role="alert" class="text-sm text-destructive">
      {{ $t("search_index.failed") }}
    </p>
    <p v-if="!progress && !failed" role="status">
      {{ $t("search_index.loading") }}
    </p>
    <p v-else-if="progress && !progress.enabled">
      {{ $t("search_index.disabled") }}
    </p>
    <template v-else-if="progress?.enabled">
      <BaseCard v-for="section in sections" :key="section.key" plain-title>
        <template #title>
          <BaseSectionHeader>
            {{ $t("search_index." + section.key) }}
            <template #description>{{ $t("search_index." + section.key + "_note") }}</template>
          </BaseSectionHeader>
        </template>
        <div class="flex flex-col gap-3 border-t p-4">
          <p v-if="!section.counts.enabled" class="text-sm text-muted-foreground">
            {{ $t("search_index.photo_disabled") }}
          </p>
          <template v-else>
            <div class="flex items-center justify-between gap-2">
              <span class="text-2xl font-semibold">
                {{
                  $t("search_index.indexed", {
                    indexed: processed(section.counts),
                    total: section.counts.total,
                  })
                }}
              </span>
              <Badge :variant="section.counts.ready ? 'default' : 'secondary'">
                {{ $t(section.counts.ready ? "search_index.ready" : "search_index.pending") }}
              </Badge>
            </div>
            <progress
              class="h-3 w-full accent-primary"
              :value="percent(section.counts)"
              max="100"
              :aria-label="$t('search_index.' + section.key)"
            />
            <ul class="flex flex-wrap gap-x-4 gap-y-1 text-sm text-muted-foreground">
              <li>
                {{ $t("search_index.vectors", { count: section.counts.indexed }) }}
              </li>
              <li v-if="section.key === 'text'">
                {{ $t("search_index.stale", { count: section.counts.stale }) }}
              </li>
              <li v-else>
                {{
                  $t("search_index.no_signal", {
                    count: section.counts.noSignal,
                  })
                }}
              </li>
              <li>
                {{
                  $t("search_index.remaining", {
                    count: section.counts.total - processed(section.counts) - section.counts.stale,
                  })
                }}
              </li>
            </ul>
          </template>
        </div>
      </BaseCard>
    </template>
  </BaseContainer>
</template>
