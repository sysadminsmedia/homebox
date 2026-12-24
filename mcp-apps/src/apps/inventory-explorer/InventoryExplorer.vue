<script setup lang="ts">
import { computed, reactive, ref, watch } from "vue";
import {
  Archive,
  ChevronLeft,
  ChevronRight,
  ExternalLink,
  Image as ImageIcon,
  LayoutGrid,
  List,
  Loader2,
  Minus,
  Package,
  Plus,
  Search,
} from "lucide-vue-next";
import { useMcpApp } from "@/shared/useMcpApp";
import { buildHomeboxItemUrl, cn, formatMoney } from "@/shared/cn";
import type { EntityQueryResult, InventoryItem } from "@/shared/types";

const { config, toolInput, toolResult, error, callTool, openLink } =
  useMcpApp<EntityQueryResult>("homebox-inventory-explorer");

const items = ref<InventoryItem[]>([]);
const total = ref(0);
const page = ref(1);
const pageSize = ref(50);
const query = ref("");
const viewMode = ref<"table" | "grid">("table");
const includeArchived = ref(false);
const showThumbnails = ref(true);
const loading = ref(false);
const busyId = ref<string | null>(null);
const localError = ref<string | null>(null);
const baseArgs = ref<Record<string, unknown>>({});
const isAssetLookup = ref(false);
const thumbnails = reactive<Record<string, string>>({});
const loadingThumbIds = reactive<Record<string, boolean>>({});

watch(
  toolInput,
  inp => {
    if (!inp) return;
    // assets_get_by_id passes only { id: "..." }
    isAssetLookup.value = typeof inp.id === "string" && Object.keys(inp).every(k => k === "id");
    baseArgs.value = { ...inp };
    if (typeof inp.q === "string") query.value = inp.q;
    if (typeof inp.page === "number" && inp.page > 0) page.value = inp.page;
    if (typeof inp.pageSize === "number" && inp.pageSize > 0) pageSize.value = inp.pageSize;
    if (typeof inp.includeArchived === "boolean") includeArchived.value = inp.includeArchived;
  },
  { immediate: true },
);

watch(
  toolResult,
  res => {
    if (!res) return;
    items.value = res.items ?? [];
    total.value = res.total ?? items.value.length;
    if (typeof res.page === "number" && res.page > 0) page.value = res.page;
    if (typeof res.pageSize === "number" && res.pageSize > 0) pageSize.value = res.pageSize;
    localError.value = null;
    if (showThumbnails.value) {
      void loadVisibleThumbnails();
    }
  },
  { immediate: true },
);

const currency = computed(() => config.value.currency || "USD");
const canEdit = computed(() => !config.value.readonly);
const totalPages = computed(() => (isAssetLookup.value ? 1 : Math.max(1, Math.ceil(total.value / pageSize.value))));

async function fetchItems(nextPage = page.value) {
  loading.value = true;
  localError.value = null;
  isAssetLookup.value = false;
  page.value = nextPage;
  try {
    // Preserve original items_list filters (tagIds, parentIds, isLocation, entityTypeIds, sort, etc.)
    const preserved = { ...baseArgs.value };
    delete preserved.id;
    const args: Record<string, unknown> = {
      ...preserved,
      page: page.value,
      pageSize: pageSize.value,
      includeArchived: includeArchived.value,
    };
    const trimmed = query.value.trim();
    if (trimmed) {
      args.q = trimmed;
    } else {
      delete args.q;
    }
    baseArgs.value = args;
    const res = await callTool<EntityQueryResult>("items_list", args);
    items.value = res.items ?? [];
    total.value = res.total ?? items.value.length;
    if (typeof res.page === "number" && res.page > 0) page.value = res.page;
    if (typeof res.pageSize === "number" && res.pageSize > 0) pageSize.value = res.pageSize;
    if (showThumbnails.value) {
      void loadVisibleThumbnails();
    }
  } catch (err) {
    localError.value = err instanceof Error ? err.message : String(err);
  } finally {
    loading.value = false;
  }
}

async function loadVisibleThumbnails() {
  for (const item of items.value) {
    if ((!item.thumbnailId && !item.imageId) || thumbnails[item.id] !== undefined || loadingThumbIds[item.id]) {
      continue;
    }
    loadingThumbIds[item.id] = true;
    try {
      const res = await callTool<{ entityId: string; dataUrl?: string }>("items_thumbnail_get", { id: item.id });
      thumbnails[item.id] = res.dataUrl ?? "";
    } catch {
      // Do not cache failures so toggling thumbnails or refetching can retry.
    } finally {
      delete loadingThumbIds[item.id];
    }
  }
}

watch(showThumbnails, enabled => {
  if (enabled) void loadVisibleThumbnails();
});

async function adjustQuantity(item: InventoryItem, delta: number) {
  if (!canEdit.value) return;
  const nextQty = Math.max(0, (item.quantity ?? 1) + delta);
  busyId.value = item.id;
  localError.value = null;
  try {
    await callTool("items_patch", { id: item.id, quantity: nextQty });
    item.quantity = nextQty;
  } catch (err) {
    localError.value = err instanceof Error ? err.message : String(err);
  } finally {
    busyId.value = null;
  }
}

function itemUrl(item: InventoryItem) {
  if (!config.value.webUrl) return "";
  const isLoc = Boolean(item.entityType?.isLocation);
  return buildHomeboxItemUrl(config.value.webUrl, config.value.appBase, item.id, isLoc);
}

function itemValue(item: InventoryItem) {
  if (item.estimatedMarketValue != null) return item.estimatedMarketValue;
  return item.purchasePrice ?? 0;
}
</script>

<template>
  <div class="p-4 space-y-3 text-sm">
    <!-- Header & Search -->
    <header class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex items-center gap-2">
        <div class="flex h-8 w-8 items-center justify-center rounded-md bg-primary/15 text-primary">
          <Package class="h-4 w-4" />
        </div>
        <div>
          <h1 class="text-base font-semibold leading-tight">Inventory Explorer</h1>
          <p class="text-xs text-muted-foreground tabular-nums">{{ total }} matching entries</p>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <form class="relative" @submit.prevent="fetchItems(1)">
          <Search class="pointer-events-none absolute left-2 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <input
            v-model="query"
            type="search"
            placeholder="Search items…"
            class="h-8 w-44 rounded-md border bg-card pl-7 pr-2 text-xs focus:outline-none focus:ring-1 focus:ring-ring sm:w-56"
          />
        </form>

        <button
          type="button"
          :class="
            cn(
              'inline-flex h-8 items-center gap-1 rounded-md border px-2 text-xs',
              includeArchived ? 'bg-primary text-primary-foreground border-primary' : 'bg-card text-muted-foreground',
            )
          "
          title="Include archived items"
          @click="
            includeArchived = !includeArchived;
            fetchItems(1);
          "
        >
          <Archive class="h-3.5 w-3.5" />
          <span class="hidden sm:inline">Archived</span>
        </button>

        <button
          type="button"
          :class="
            cn(
              'inline-flex h-8 items-center gap-1 rounded-md border px-2 text-xs',
              showThumbnails ? 'bg-accent text-accent-foreground border-primary/30' : 'bg-card text-muted-foreground',
            )
          "
          title="Toggle thumbnails"
          @click="showThumbnails = !showThumbnails"
        >
          <ImageIcon class="h-3.5 w-3.5" />
        </button>

        <div class="inline-flex rounded-md border bg-muted/50 p-0.5">
          <button
            type="button"
            :class="cn('rounded p-1', viewMode === 'table' ? 'bg-card text-foreground shadow-sm' : 'text-muted-foreground')"
            aria-label="Table view"
            @click="viewMode = 'table'"
          >
            <List class="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            :class="cn('rounded p-1', viewMode === 'grid' ? 'bg-card text-foreground shadow-sm' : 'text-muted-foreground')"
            aria-label="Grid view"
            @click="viewMode = 'grid'"
          >
            <LayoutGrid class="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
    </header>

    <!-- Errors -->
    <div
      v-if="error || localError"
      class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive"
    >
      {{ localError || error }}
    </div>

    <!-- Loading -->
    <div v-if="loading && items.length === 0" class="flex items-center justify-center gap-2 rounded-lg border bg-card p-8 text-muted-foreground">
      <Loader2 class="h-4 w-4 animate-spin" />
      <span>Loading inventory…</span>
    </div>

    <!-- Empty -->
    <div v-else-if="items.length === 0" class="rounded-lg border bg-card p-8 text-center text-xs text-muted-foreground">
      No items match the current search.
    </div>

    <!-- Grid View -->
    <div v-else-if="viewMode === 'grid'" class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4">
      <article v-for="item in items" :key="item.id" class="flex flex-col overflow-hidden rounded-lg border bg-card">
        <div v-if="showThumbnails" class="flex aspect-[4/3] items-center justify-center bg-muted">
          <img
            v-if="thumbnails[item.id]"
            :src="thumbnails[item.id]"
            :alt="item.name"
            class="h-full w-full object-cover"
          />
          <Package v-else class="h-7 w-7 text-muted-foreground/50" />
        </div>
        <div class="flex flex-1 flex-col justify-between gap-2 p-2.5">
          <div>
            <div class="truncate text-xs font-semibold" :title="item.name">{{ item.name }}</div>
            <div class="truncate text-[11px] text-muted-foreground">
              {{ item.location?.name || item.parent?.name || "No location" }}
            </div>
            <div v-if="item.tags?.length" class="mt-1 flex flex-wrap gap-1">
              <span
                v-for="tag in item.tags.slice(0, 2)"
                :key="tag.id"
                class="rounded bg-accent px-1.5 py-0.5 text-[10px] text-accent-foreground"
              >
                {{ tag.name }}
              </span>
            </div>
          </div>
          <div class="flex items-center justify-between gap-1 pt-1 border-t">
            <span class="text-xs font-medium tabular-nums">{{ formatMoney(itemValue(item), currency) }}</span>
            <div class="flex items-center gap-1">
              <button
                v-if="canEdit"
                type="button"
                :disabled="busyId === item.id || (item.quantity ?? 1) <= 0"
                class="rounded border p-0.5 hover:bg-muted disabled:opacity-40"
                title="Decrease quantity"
                @click="adjustQuantity(item, -1)"
              >
                <Minus class="h-3 w-3" />
              </button>
              <span class="min-w-[1.25rem] text-center text-[11px] tabular-nums">{{ item.quantity ?? 1 }}</span>
              <button
                v-if="canEdit"
                type="button"
                :disabled="busyId === item.id"
                class="rounded border p-0.5 hover:bg-muted disabled:opacity-40"
                title="Increase quantity"
                @click="adjustQuantity(item, 1)"
              >
                <Plus class="h-3 w-3" />
              </button>
              <button
                v-if="itemUrl(item)"
                type="button"
                class="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
                title="Open in Homebox"
                @click="openLink(itemUrl(item))"
              >
                <ExternalLink class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
        </div>
      </article>
    </div>

    <!-- Table View -->
    <div v-else class="overflow-x-auto rounded-lg border bg-card">
      <table class="w-full text-left text-xs">
        <thead class="border-b bg-muted/50 text-[11px] font-medium text-muted-foreground">
          <tr>
            <th class="px-3 py-2">Item</th>
            <th class="px-3 py-2 hidden sm:table-cell">Location</th>
            <th class="px-3 py-2 hidden md:table-cell">Tags</th>
            <th class="px-3 py-2 text-center">Qty</th>
            <th class="px-3 py-2 text-right">Value</th>
            <th class="px-3 py-2 w-8"></th>
          </tr>
        </thead>
        <tbody class="divide-y">
          <tr v-for="item in items" :key="item.id" class="hover:bg-muted/30">
            <td class="px-3 py-2">
              <div class="flex items-center gap-2">
                <div
                  v-if="showThumbnails"
                  class="flex h-8 w-8 shrink-0 items-center justify-center overflow-hidden rounded bg-muted"
                >
                  <img
                    v-if="thumbnails[item.id]"
                    :src="thumbnails[item.id]"
                    :alt="item.name"
                    class="h-full w-full object-cover"
                  />
                  <Package v-else class="h-4 w-4 text-muted-foreground/50" />
                </div>
                <div class="min-w-0">
                  <div class="truncate font-medium max-w-[200px]" :title="item.name">{{ item.name }}</div>
                  <div v-if="item.description" class="truncate text-[11px] text-muted-foreground max-w-[200px]">
                    {{ item.description }}
                  </div>
                </div>
              </div>
            </td>
            <td class="px-3 py-2 hidden sm:table-cell text-muted-foreground">
              {{ item.location?.name || item.parent?.name || "—" }}
            </td>
            <td class="px-3 py-2 hidden md:table-cell">
              <div class="flex flex-wrap gap-1">
                <span
                  v-for="tag in (item.tags || []).slice(0, 3)"
                  :key="tag.id"
                  class="rounded bg-accent px-1.5 py-0.5 text-[10px] text-accent-foreground"
                >
                  {{ tag.name }}
                </span>
              </div>
            </td>
            <td class="px-3 py-2">
              <div class="flex items-center justify-center gap-1">
                <button
                  v-if="canEdit"
                  type="button"
                  :disabled="busyId === item.id || (item.quantity ?? 1) <= 0"
                  class="rounded border p-0.5 hover:bg-muted disabled:opacity-40"
                  title="Decrease quantity"
                  @click="adjustQuantity(item, -1)"
                >
                  <Minus class="h-3 w-3" />
                </button>
                <span class="min-w-[1.5rem] text-center tabular-nums">{{ item.quantity ?? 1 }}</span>
                <button
                  v-if="canEdit"
                  type="button"
                  :disabled="busyId === item.id"
                  class="rounded border p-0.5 hover:bg-muted disabled:opacity-40"
                  title="Increase quantity"
                  @click="adjustQuantity(item, 1)"
                >
                  <Plus class="h-3 w-3" />
                </button>
              </div>
            </td>
            <td class="px-3 py-2 text-right font-medium tabular-nums">
              {{ formatMoney(itemValue(item), currency) }}
            </td>
            <td class="px-3 py-2 text-right">
              <button
                v-if="itemUrl(item)"
                type="button"
                class="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
                title="Open in Homebox"
                @click="openLink(itemUrl(item))"
              >
                <ExternalLink class="h-3.5 w-3.5" />
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Pagination -->
    <footer v-if="totalPages > 1" class="flex items-center justify-between text-xs text-muted-foreground">
      <span>Page {{ page }} of {{ totalPages }}</span>
      <div class="flex items-center gap-1">
        <button
          type="button"
          :disabled="page <= 1 || loading"
          class="inline-flex h-7 items-center gap-1 rounded-md border bg-card px-2 hover:bg-muted disabled:opacity-40"
          @click="fetchItems(page - 1)"
        >
          <ChevronLeft class="h-3.5 w-3.5" />
          Prev
        </button>
        <button
          type="button"
          :disabled="page >= totalPages || loading"
          class="inline-flex h-7 items-center gap-1 rounded-md border bg-card px-2 hover:bg-muted disabled:opacity-40"
          @click="fetchItems(page + 1)"
        >
          Next
          <ChevronRight class="h-3.5 w-3.5" />
        </button>
      </div>
    </footer>
  </div>
</template>
