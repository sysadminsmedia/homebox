<script setup lang="ts">
import { computed, ref, watch } from "vue";
import {
  BarChart3,
  Calendar,
  ExternalLink,
  Loader2,
  MapPin,
  Package,
  RefreshCw,
  Store,
  Tag,
  TrendingUp,
  X,
} from "lucide-vue-next";
import { useMcpApp } from "@/shared/useMcpApp";
import { buildHomeboxItemUrl, cn, formatMoney } from "@/shared/cn";
import type { SpendBucket, SpendSummary } from "@/shared/types";

type Dimension = "location" | "vendor" | "tag" | "month";

const { config, toolInput, toolResult, error, callTool, openLink } =
  useMcpApp<SpendSummary>("homebox-spend-dashboard");

const summary = ref<SpendSummary | null>(null);
const activeDim = ref<Dimension>("location");
const startDate = ref("");
const endDate = ref("");
const loading = ref(false);
const localError = ref<string | null>(null);
const hoveredBucket = ref<SpendBucket | null>(null);

interface DrillItem {
  id: string;
  name: string;
  quantity?: number;
  purchasePrice?: number;
  purchaseFrom?: string;
  locationName?: string;
}

const drillBucket = ref<SpendBucket | null>(null);
const drillDim = ref<Dimension | null>(null);
const drillItems = ref<DrillItem[]>([]);
const drillTotal = ref(0);
const drillLoading = ref(false);
const baseArgs = ref<Record<string, unknown>>({});

watch(
  toolInput,
  inp => {
    if (!inp) return;
    baseArgs.value = { ...inp };
    if (typeof inp.startDate === "string") startDate.value = inp.startDate;
    if (typeof inp.endDate === "string") endDate.value = inp.endDate;
  },
  { immediate: true },
);

watch(
  toolResult,
  res => {
    if (res) {
      summary.value = res;
      localError.value = null;
    }
  },
  { immediate: true },
);

const currency = computed(() => config.value.currency || "USD");

const activeBuckets = computed<SpendBucket[]>(() => {
  if (!summary.value) return [];
  switch (activeDim.value) {
    case "vendor":
      return summary.value.byVendor ?? [];
    case "tag":
      return summary.value.byTag ?? [];
    case "month":
      return [...(summary.value.byMonth ?? [])].sort((a, b) => a.key.localeCompare(b.key));
    case "location":
    default:
      return summary.value.byLocation ?? [];
  }
});

const maxBucketTotal = computed(() => {
  const vals = activeBuckets.value.map(b => b.total);
  return Math.max(1, ...vals);
});

const topLocation = computed(() => summary.value?.byLocation?.[0] ?? null);
const topVendor = computed(() => summary.value?.byVendor?.[0] ?? null);

// SVG Line chart geometry for "month" view
const lineChart = computed(() => {
  const buckets = activeBuckets.value;
  const w = 680;
  const h = 240;
  const padL = 62;
  const padR = 20;
  const padT = 18;
  const padB = 46;
  const plotW = w - padL - padR;
  const plotH = h - padT - padB;
  const maxV = maxBucketTotal.value;

  const pts = buckets.map((b, i) => {
    const x = buckets.length > 1 ? padL + (i / (buckets.length - 1)) * plotW : padL + plotW / 2;
    const y = padT + plotH - (b.total / maxV) * plotH;
    return { x, y, bucket: b };
  });

  const path = pts.map((p, i) => `${i === 0 ? "M" : "L"} ${p.x.toFixed(1)} ${p.y.toFixed(1)}`).join(" ");
  const areaPath =
    pts.length > 0
      ? `${path} L ${pts[pts.length - 1].x.toFixed(1)} ${(padT + plotH).toFixed(1)} L ${pts[0].x.toFixed(1)} ${(padT + plotH).toFixed(1)} Z`
      : "";

  const yTicks = [0, 0.5, 1].map(frac => ({
    y: padT + plotH - frac * plotH,
    label: formatMoney(maxV * frac, currency.value),
  }));

  return { w, h, padL, padR, padT, padB, plotH, pts, path, areaPath, yTicks };
});

function canDrillDown(_bucket: SpendBucket): boolean {
  return true;
}

async function refreshSummary() {
  loading.value = true;
  localError.value = null;
  try {
    // Preserve original filters (locationIds, tagIds, topN) when updating dates.
    const args: Record<string, unknown> = { topN: 20, ...baseArgs.value };
    if (startDate.value) {
      args.startDate = startDate.value;
    } else {
      delete args.startDate;
    }
    if (endDate.value) {
      args.endDate = endDate.value;
    } else {
      delete args.endDate;
    }
    baseArgs.value = args;
    summary.value = await callTool<SpendSummary>("reporting_spend_summary", args);
    drillBucket.value = null;
    drillItems.value = [];
    drillTotal.value = 0;
  } catch (err) {
    localError.value = err instanceof Error ? err.message : String(err);
  } finally {
    loading.value = false;
  }
}

let drillRequestSeq = 0;

async function onSelectBucket(bucket: SpendBucket) {
  if (!canDrillDown(bucket)) return;
  const reqId = ++drillRequestSeq;
  drillBucket.value = bucket;
  drillDim.value = activeDim.value;
  drillItems.value = [];
  drillTotal.value = 0;
  drillLoading.value = true;
  localError.value = null;
  try {
    // Use the last applied filters from baseArgs (not unapplied date input edits).
    const args: Record<string, unknown> = {
      dimension: activeDim.value,
      key: bucket.key,
      limit: 25,
    };
    if (typeof baseArgs.value.startDate === "string" && baseArgs.value.startDate) {
      args.startDate = baseArgs.value.startDate;
    }
    if (typeof baseArgs.value.endDate === "string" && baseArgs.value.endDate) {
      args.endDate = baseArgs.value.endDate;
    }
    if (Array.isArray(baseArgs.value.locationIds) && baseArgs.value.locationIds.length > 0) {
      args.locationIds = baseArgs.value.locationIds;
    }
    if (Array.isArray(baseArgs.value.tagIds) && baseArgs.value.tagIds.length > 0) {
      args.tagIds = baseArgs.value.tagIds;
    }
    const res = await callTool<{ items: DrillItem[]; total: number }>("reporting_spend_items", args);
    if (reqId !== drillRequestSeq) return;
    drillItems.value = res.items ?? [];
    drillTotal.value = res.total ?? drillItems.value.length;
  } catch (err) {
    if (reqId !== drillRequestSeq) return;
    localError.value = err instanceof Error ? err.message : String(err);
  } finally {
    if (reqId === drillRequestSeq) {
      drillLoading.value = false;
    }
  }
}

function itemUrl(item: DrillItem) {
  if (!config.value.webUrl) return "";
  return buildHomeboxItemUrl(config.value.webUrl, config.value.appBase, item.id, false);
}

const tabs: Array<{ id: Dimension; label: string; icon: typeof MapPin }> = [
  { id: "location", label: "Location", icon: MapPin },
  { id: "vendor", label: "Vendor", icon: Store },
  { id: "tag", label: "Tag", icon: Tag },
  { id: "month", label: "Over Time", icon: TrendingUp },
];
</script>

<template>
  <div class="p-4 space-y-4 text-sm">
    <!-- Header -->
    <header class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex items-center gap-2">
        <div class="flex h-8 w-8 items-center justify-center rounded-md bg-primary/15 text-primary">
          <BarChart3 class="h-4 w-4" />
        </div>
        <div>
          <h1 class="text-base font-semibold leading-tight">Spend &amp; Valuation</h1>
          <p class="text-xs text-muted-foreground">Interactive Homebox purchase summary</p>
        </div>
      </div>

      <form class="flex flex-wrap items-center gap-2" @submit.prevent="refreshSummary">
        <label class="flex items-center gap-1.5 text-xs text-muted-foreground">
          <Calendar class="h-3.5 w-3.5" />
          <input
            v-model="startDate"
            type="date"
            aria-label="Start date"
            class="h-8 rounded-md border bg-card px-2 text-xs text-foreground"
          />
        </label>
        <span class="text-xs text-muted-foreground">to</span>
        <input
          v-model="endDate"
          type="date"
          aria-label="End date"
          class="h-8 rounded-md border bg-card px-2 text-xs text-foreground"
        />
        <button
          type="submit"
          :disabled="loading"
          class="inline-flex h-8 items-center gap-1.5 rounded-md bg-primary px-3 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50"
        >
          <Loader2 v-if="loading" class="h-3.5 w-3.5 animate-spin" />
          <RefreshCw v-else class="h-3.5 w-3.5" />
          Apply
        </button>
      </form>
    </header>

    <!-- Errors -->
    <div
      v-if="error || localError"
      class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive"
    >
      {{ localError || error }}
    </div>

    <!-- Waiting state -->
    <div v-if="!summary" class="flex items-center justify-center gap-2 rounded-lg border bg-card p-8 text-muted-foreground">
      <Loader2 class="h-4 w-4 animate-spin" />
      <span>Waiting for spend summary data…</span>
    </div>

    <template v-else>
      <!-- KPI cards -->
      <section class="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <div class="rounded-lg border bg-card p-3">
          <div class="text-xs text-muted-foreground">Total Spend</div>
          <div class="mt-1 text-lg font-semibold tabular-nums">
            {{ formatMoney(summary.totalSpend, currency) }}
          </div>
        </div>
        <div class="rounded-lg border bg-card p-3">
          <div class="text-xs text-muted-foreground">Matched Items</div>
          <div class="mt-1 text-lg font-semibold tabular-nums">
            {{ summary.matched }}
            <span class="text-xs font-normal text-muted-foreground">/ {{ summary.scanned }}</span>
          </div>
        </div>
        <div class="rounded-lg border bg-card p-3">
          <div class="text-xs text-muted-foreground">Top Location</div>
          <div class="mt-1 truncate text-sm font-semibold" :title="topLocation?.label">
            {{ topLocation ? topLocation.label : "—" }}
          </div>
          <div v-if="topLocation" class="text-xs text-muted-foreground tabular-nums">
            {{ formatMoney(topLocation.total, currency) }}
          </div>
        </div>
        <div class="rounded-lg border bg-card p-3">
          <div class="text-xs text-muted-foreground">Top Vendor</div>
          <div class="mt-1 truncate text-sm font-semibold" :title="topVendor?.label">
            {{ topVendor ? topVendor.label : "—" }}
          </div>
          <div v-if="topVendor" class="text-xs text-muted-foreground tabular-nums">
            {{ formatMoney(topVendor.total, currency) }}
          </div>
        </div>
      </section>

      <!-- Tabs + Chart Card -->
      <section class="rounded-lg border bg-card p-3 space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="inline-flex rounded-md border bg-muted/50 p-0.5">
            <button
              v-for="tab in tabs"
              :key="tab.id"
              type="button"
              :class="
                cn(
                  'inline-flex items-center gap-1.5 rounded px-2.5 py-1 text-xs font-medium transition-colors',
                  activeDim === tab.id
                    ? 'bg-card text-foreground shadow-sm'
                    : 'text-muted-foreground hover:text-foreground',
                )
              "
              @click="
                activeDim = tab.id;
                hoveredBucket = null;
              "
            >
              <component :is="tab.icon" class="h-3.5 w-3.5" />
              {{ tab.label }}
            </button>
          </div>
          <div class="text-xs text-muted-foreground">
            <span v-if="hoveredBucket" class="font-medium text-foreground">
              {{ hoveredBucket.label }}: {{ formatMoney(hoveredBucket.total, currency) }}
              ({{ hoveredBucket.count }} items)
            </span>
            <span v-else-if="activeDim !== 'month'">Click a bar to drill down into items</span>
          </div>
        </div>

        <div v-if="activeBuckets.length === 0" class="py-8 text-center text-xs text-muted-foreground">
          No spend data in this category.
        </div>

        <!-- Inline SVG Line Chart (byMonth) -->
        <div v-else-if="activeDim === 'month'" class="w-full overflow-x-auto">
          <svg
            :viewBox="`0 0 ${lineChart.w} ${lineChart.h}`"
            class="w-full h-auto text-primary"
            role="img"
            aria-label="Spend over time line chart"
          >
            <g v-for="(tick, idx) in lineChart.yTicks" :key="idx">
              <line
                :x1="lineChart.padL"
                :x2="lineChart.w - lineChart.padR"
                :y1="tick.y"
                :y2="tick.y"
                stroke="hsl(var(--border))"
                stroke-dasharray="3 3"
              />
              <text
                :x="lineChart.padL - 8"
                :y="tick.y + 4"
                text-anchor="end"
                font-size="10"
                fill="hsl(var(--muted-foreground))"
              >
                {{ tick.label }}
              </text>
            </g>
            <path v-if="lineChart.areaPath" :d="lineChart.areaPath" fill="currentColor" fill-opacity="0.12" />
            <path
              v-if="lineChart.path"
              :d="lineChart.path"
              fill="none"
              stroke="currentColor"
              stroke-width="2.25"
              stroke-linejoin="round"
              stroke-linecap="round"
            />
            <g v-for="pt in lineChart.pts" :key="pt.bucket.key">
              <circle
                :cx="pt.x"
                :cy="pt.y"
                :r="hoveredBucket?.key === pt.bucket.key ? 5.5 : 3.5"
                fill="hsl(var(--card))"
                stroke="currentColor"
                stroke-width="2"
                role="button"
                tabindex="0"
                :aria-label="`${pt.bucket.label}: ${formatMoney(pt.bucket.total, currency)}`"
                class="cursor-pointer transition-all"
                @mouseenter="hoveredBucket = pt.bucket"
                @mouseleave="hoveredBucket = null"
                @click="onSelectBucket(pt.bucket)"
                @keydown.enter.prevent="onSelectBucket(pt.bucket)"
                @keydown.space.prevent="onSelectBucket(pt.bucket)"
              />
              <text
                :x="pt.x"
                :y="lineChart.padT + lineChart.plotH + 18"
                text-anchor="middle"
                font-size="10"
                fill="hsl(var(--muted-foreground))"
              >
                {{ pt.bucket.label }}
              </text>
            </g>
          </svg>
        </div>

        <!-- Inline SVG Horizontal Bar Chart -->
        <div v-else class="space-y-1.5">
          <button
            v-for="bucket in activeBuckets"
            :key="bucket.key"
            type="button"
            :disabled="!canDrillDown(bucket)"
            :class="
              cn(
                'group flex w-full items-center gap-2 rounded-md px-1.5 py-1 text-left transition-colors',
                canDrillDown(bucket) ? 'hover:bg-muted/60 cursor-pointer' : 'cursor-default opacity-80',
              )
            "
            @mouseenter="hoveredBucket = bucket"
            @mouseleave="hoveredBucket = null"
            @click="onSelectBucket(bucket)"
          >
            <span class="w-32 shrink-0 truncate text-xs font-medium" :title="bucket.label">
              {{ bucket.label }}
            </span>
            <div class="relative h-5 flex-1 overflow-hidden rounded bg-muted">
              <svg class="h-full w-full" preserveAspectRatio="none" viewBox="0 0 100 10" aria-hidden="true">
                <rect
                  x="0"
                  y="0"
                  :width="Math.max(1, (bucket.total / maxBucketTotal) * 100)"
                  height="10"
                  rx="1.5"
                  fill="hsl(var(--primary))"
                  :opacity="drillBucket?.key === bucket.key ? 1 : 0.85"
                />
              </svg>
            </div>
            <span class="w-24 shrink-0 text-right text-xs font-medium tabular-nums">
              {{ formatMoney(bucket.total, currency) }}
            </span>
            <span class="w-10 shrink-0 text-right text-[11px] text-muted-foreground tabular-nums">
              {{ bucket.count }}×
            </span>
          </button>
        </div>
      </section>

      <!-- Drill-down panel -->
      <section v-if="drillBucket" class="rounded-lg border bg-card p-3 space-y-2">
        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-2 text-xs font-semibold">
            <Package class="h-3.5 w-3.5 text-primary" />
            <span>
              Items for {{ drillDim }}: <span class="text-primary">{{ drillBucket.label }}</span>
            </span>
          </div>
          <button
            type="button"
            class="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
            aria-label="Close drill-down"
            @click="
              drillBucket = null;
              drillItems = [];
            "
          >
            <X class="h-3.5 w-3.5" />
          </button>
        </div>

        <div v-if="drillLoading" class="flex items-center gap-2 py-4 text-xs text-muted-foreground">
          <Loader2 class="h-3.5 w-3.5 animate-spin" />
          <span>Loading matching items…</span>
        </div>
        <div v-else-if="drillItems.length === 0" class="py-3 text-xs text-muted-foreground">
          No matching items found.
        </div>
        <ul v-else class="divide-y">
          <li v-for="item in drillItems" :key="item.id" class="flex items-center justify-between gap-2 py-1.5">
            <div class="min-w-0">
              <div class="truncate text-xs font-medium">{{ item.name }}</div>
              <div class="truncate text-[11px] text-muted-foreground">
                {{ item.locationName || "No location" }}
                <span v-if="item.quantity && item.quantity > 1"> · Qty {{ item.quantity }}</span>
              </div>
            </div>
            <div class="flex shrink-0 items-center gap-2">
              <span class="text-xs font-medium tabular-nums">
                {{ formatMoney(item.purchasePrice ?? 0, currency) }}
              </span>
              <button
                v-if="itemUrl(item)"
                type="button"
                class="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
                title="Open in Homebox"
                @click="openLink(itemUrl(item))"
              >
                <ExternalLink class="h-3.5 w-3.5" />
              </button>
            </div>
          </li>
        </ul>
        <p v-if="!drillLoading && drillTotal > drillItems.length" class="text-[11px] text-muted-foreground">
          Showing {{ drillItems.length }} of {{ drillTotal }} matching items.
        </p>
      </section>
    </template>
  </div>
</template>
