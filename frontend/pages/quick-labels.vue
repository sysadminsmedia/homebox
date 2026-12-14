<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { watchDebounced } from "@vueuse/core";
  import BaseContainer from "@/components/Base/Container.vue";
  import { Card } from "@/components/ui/card";
  import { Button } from "@/components/ui/button";
  import { Badge } from "@/components/ui/badge";
  import { Label } from "@/components/ui/label";
  import { Input } from "@/components/ui/input";
  import { Switch } from "@/components/ui/switch";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { toast } from "@/components/ui/sonner";
  import ItemSelector from "~/components/Item/Selector.vue";
  import MdiPrinter from "~icons/mdi/printer";
  import MdiDownload from "~icons/mdi/download";
  import MdiClose from "~icons/mdi/close";
  import MdiRestore from "~icons/mdi/restore";
  import MdiLoading from "~icons/mdi/loading";
  import type { LabelmakerQuickLabelPreset, QuickLabelOut } from "~~/lib/api/types/data-contracts";
  import type { QuickLabelFileFormat, QuickLabelOptions } from "~~/lib/api/classes/quick-labels";
  import {
    defaultQuickLabelSettings,
    printQuickLabels,
    takeQuickLabelSelection,
    useQuickLabelSettings,
  } from "~/composables/use-quick-labels";
  import { Permission, usePermissions } from "~/composables/use-permissions";
  import { apiErrorMessage } from "~/lib/api/errors";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();
  useHead({ title: `HomeBox | ${t("quick_labels.title")}` });

  const api = useUserApi();
  const route = useRoute();
  const { can, loaded } = usePermissions();
  const settings = useQuickLabelSettings();

  const CUSTOM = "custom";
  const presets = ref<LabelmakerQuickLabelPreset[]>([]);
  const ids = ref<string[]>([]);
  const labels = ref<QuickLabelOut[]>([]);
  const baseUrlUsed = ref("");
  const loading = ref(false);
  const busyFormat = ref<string | null>(null);
  const error = ref<string | null>(null);

  const allowed = computed(() => can(Permission.LabelsPrint, Permission.ItemsView));
  const preset = computed(() => presets.value.find(p => p.key === settings.value.preset) ?? null);
  const isCustom = computed(() => settings.value.preset === CUSTOM);

  // --- selection ---------------------------------------------------------
  const { query, results, isLoading: searching, triggerSearch } = useItemSearch(api);
  const picked = ref<{ id: string; name: string } | null>(null);
  watch(picked, p => {
    if (p && !ids.value.includes(p.id)) {
      ids.value = [...ids.value, p.id];
    }
    picked.value = null;
  });

  const names = computed(() => new Map(labels.value.map(l => [l.entityId, l.name])));
  const remove = (id: string) => (ids.value = ids.value.filter(x => x !== id));

  // --- options -------------------------------------------------------------
  const options = computed<QuickLabelOptions>(() => {
    const s = settings.value;
    return {
      preset: isCustom.value ? "" : s.preset,
      height: isCustom.value ? Number(s.height) || 12 : 0,
      width: Number(s.width) || 0,
      margin: s.margin === null || s.margin === undefined || String(s.margin) === "" ? -1 : Number(s.margin),
      qrSize: Number(s.qrSize) || 0,
      errorCorrection: s.errorCorrection,
      quietZone: Number(s.quietZone),
      showName: s.showName,
      showAssetId: s.showAssetId,
      fontSize: Number(s.fontSize) || 0,
      maxLength: Number(s.maxLength) || 0,
      compact: s.compact,
      baseUrl: s.baseUrl.trim(),
      copies: Math.min(50, Math.max(1, Number(s.copies) || 1)),
      dpi: Number(s.dpi) || 360,
    };
  });

  const refresh = async () => {
    error.value = null;
    if (!ids.value.length || !allowed.value) {
      labels.value = [];
      return;
    }
    loading.value = true;
    try {
      const res = await api.quickLabels.preview(ids.value, options.value);
      if (res.error) {
        error.value = apiErrorMessage(t, res);
        labels.value = [];
        return;
      }
      labels.value = res.data.labels ?? [];
      baseUrlUsed.value = res.data.baseUrl;
    } finally {
      loading.value = false;
    }
  };

  watchDebounced([ids, options, allowed], refresh, { debounce: 300, deep: true });

  const svgSrc = (svg: string) => `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;

  // Preview scale: labels are tiny, so show them enlarged but in true proportion.
  const zoom = ref(3);

  // --- output ---------------------------------------------------------------
  const download = async (format: QuickLabelFileFormat) => {
    busyFormat.value = format;
    try {
      const blob = await api.quickLabels.download(ids.value, format, options.value);
      const many = ids.value.length > 1 && format !== "pdf";
      const name = `labels.${many ? "zip" : format}`;
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = name;
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (e) {
      toast.error(t("quick_labels.download_failed"), { description: (e as Error).message });
    } finally {
      busyFormat.value = null;
    }
  };

  const print = () => {
    if (!labels.value.length) return;
    printQuickLabels(labels.value, options.value.copies ?? 1);
  };

  const reset = () => {
    settings.value = defaultQuickLabelSettings();
  };

  onMounted(async () => {
    const handed = takeQuickLabelSelection();
    const fromQuery = String(route.query.ids ?? "")
      .split(",")
      .map(s => s.trim())
      .filter(Boolean);
    ids.value = [...new Set([...handed, ...fromQuery])].slice(0, 500);

    const res = await api.quickLabels.presets();
    if (!res.error) {
      presets.value = res.data ?? [];
      if (settings.value.preset !== CUSTOM && !presets.value.some(p => p.key === settings.value.preset)) {
        settings.value.preset = presets.value[0]?.key ?? CUSTOM;
      }
    }
    await refresh();
  });
</script>

<template>
  <BaseContainer>
    <Card class="mb-3 p-3">
      <h1 class="text-2xl">{{ $t("quick_labels.title") }}</h1>
      <p class="text-sm text-muted-foreground">{{ $t("quick_labels.subtitle") }}</p>
    </Card>

    <div v-if="loaded && !allowed" class="rounded-md border bg-card p-4 text-sm text-muted-foreground">
      {{ $t("quick_labels.not_allowed") }}
    </div>

    <div v-else class="grid gap-4 lg:grid-cols-[minmax(320px,400px)_1fr]">
      <!-- settings -->
      <Card class="flex flex-col gap-4 p-4">
        <div class="flex items-center justify-between">
          <h2 class="font-semibold">{{ $t("quick_labels.settings") }}</h2>
          <Button variant="ghost" size="sm" @click="reset">
            <MdiRestore class="mr-1 size-4" />
            {{ $t("quick_labels.reset") }}
          </Button>
        </div>

        <div class="flex flex-col gap-1.5">
          <Label>{{ $t("quick_labels.preset") }}</Label>
          <Select v-model="settings.preset">
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="p in presets" :key="p.key" :value="p.key"> {{ p.brand }} {{ p.name }} </SelectItem>
              <SelectItem :value="CUSTOM">{{ $t("quick_labels.custom_size") }}</SelectItem>
            </SelectContent>
          </Select>
          <p v-if="preset" class="text-xs text-muted-foreground">{{ preset.description }}</p>
        </div>

        <div class="grid grid-cols-2 gap-3">
          <div v-if="isCustom" class="flex flex-col gap-1.5">
            <Label for="ql-height">{{ $t("quick_labels.height") }}</Label>
            <Input id="ql-height" v-model.number="settings.height" type="number" min="4" max="200" step="0.5" />
          </div>
          <div class="flex flex-col gap-1.5">
            <Label for="ql-width">{{ $t("quick_labels.length") }}</Label>
            <Input id="ql-width" v-model.number="settings.width" type="number" min="0" max="500" step="1" />
          </div>
          <div class="flex flex-col gap-1.5">
            <Label for="ql-margin">{{ $t("quick_labels.margin") }}</Label>
            <Input
              id="ql-margin"
              :model-value="settings.margin ?? undefined"
              type="number"
              min="0"
              max="20"
              step="0.5"
              :placeholder="preset ? String(preset.margin) : '1'"
              @update:model-value="v => (settings.margin = v === '' || v === undefined ? null : Number(v))"
            />
          </div>
          <div class="flex flex-col gap-1.5">
            <Label for="ql-qr">{{ $t("quick_labels.qr_size") }}</Label>
            <Input id="ql-qr" v-model.number="settings.qrSize" type="number" min="0" max="200" step="0.5" />
          </div>
          <div class="flex flex-col gap-1.5">
            <Label>{{ $t("quick_labels.error_correction") }}</Label>
            <Select v-model="settings.errorCorrection">
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="l in ['L', 'M', 'Q', 'H']" :key="l" :value="l">
                  {{ $t(`quick_labels.ecc.${l}`) }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="flex flex-col gap-1.5">
            <Label for="ql-quiet">{{ $t("quick_labels.quiet_zone") }}</Label>
            <Input id="ql-quiet" v-model.number="settings.quietZone" type="number" min="0" max="4" step="1" />
          </div>
        </div>
        <p class="-mt-2 text-xs text-muted-foreground">{{ $t("quick_labels.size_hint") }}</p>

        <div class="flex flex-col gap-3">
          <label class="flex items-center justify-between gap-2 text-sm">
            {{ $t("quick_labels.show_name") }}
            <Switch v-model="settings.showName" />
          </label>
          <label class="flex items-center justify-between gap-2 text-sm">
            {{ $t("quick_labels.show_asset_id") }}
            <Switch v-model="settings.showAssetId" />
          </label>
          <div class="grid grid-cols-2 gap-3">
            <div class="flex flex-col gap-1.5">
              <Label for="ql-font">{{ $t("quick_labels.font_size") }}</Label>
              <Input id="ql-font" v-model.number="settings.fontSize" type="number" min="0" max="72" step="0.5" />
            </div>
            <div class="flex flex-col gap-1.5">
              <Label for="ql-maxlen">{{ $t("quick_labels.max_length") }}</Label>
              <Input id="ql-maxlen" v-model.number="settings.maxLength" type="number" min="0" max="500" step="1" />
            </div>
          </div>
        </div>

        <div class="flex flex-col gap-3 border-t pt-3">
          <label class="flex items-center justify-between gap-2 text-sm">
            <span class="flex flex-col">
              {{ $t("quick_labels.compact") }}
              <span class="text-xs text-muted-foreground">{{ $t("quick_labels.compact_hint") }}</span>
            </span>
            <Switch v-model="settings.compact" />
          </label>
          <div class="flex flex-col gap-1.5">
            <Label for="ql-base">{{ $t("quick_labels.base_url") }}</Label>
            <Input id="ql-base" v-model="settings.baseUrl" type="url" :placeholder="baseUrlUsed || 'https://…'" />
            <p class="text-xs text-muted-foreground">{{ $t("quick_labels.base_url_hint") }}</p>
          </div>
        </div>

        <div class="grid grid-cols-2 gap-3 border-t pt-3">
          <div class="flex flex-col gap-1.5">
            <Label for="ql-copies">{{ $t("quick_labels.copies") }}</Label>
            <Input id="ql-copies" v-model.number="settings.copies" type="number" min="1" max="50" step="1" />
          </div>
          <div class="flex flex-col gap-1.5">
            <Label for="ql-dpi">{{ $t("quick_labels.dpi") }}</Label>
            <Input id="ql-dpi" v-model.number="settings.dpi" type="number" min="72" max="1200" step="1" />
          </div>
        </div>
      </Card>

      <!-- selection, preview and output -->
      <div class="flex min-w-0 flex-col gap-4">
        <Card class="flex flex-col gap-3 p-4">
          <div class="flex flex-wrap items-end justify-between gap-2">
            <h2 class="font-semibold">
              {{ $t("quick_labels.selected", { count: ids.length }, ids.length) }}
            </h2>
            <div class="w-72 max-w-full">
              <ItemSelector
                v-model="picked"
                :items="results"
                item-text="name"
                item-value="id"
                :is-loading="searching"
                :trigger-search="triggerSearch"
                :search="query"
                :placeholder="$t('quick_labels.add_item')"
                @update:search="query = $event"
              />
            </div>
          </div>
          <div v-if="ids.length" class="flex flex-wrap gap-1">
            <Badge v-for="id in ids" :key="id" variant="secondary" class="gap-1 pr-1">
              {{ names.get(id) ?? id.slice(0, 8) }}
              <button
                type="button"
                class="rounded p-0.5 hover:bg-primary/20"
                :aria-label="$t('global.remove')"
                @click="remove(id)"
              >
                <MdiClose class="size-3" />
              </button>
            </Badge>
            <Button variant="link" size="sm" class="h-auto p-0" @click="ids = []">
              {{ $t("quick_labels.clear") }}
            </Button>
          </div>
          <p v-else class="text-sm text-muted-foreground">{{ $t("quick_labels.empty") }}</p>
        </Card>

        <Card class="flex flex-col gap-3 p-4">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h2 class="flex items-center gap-2 font-semibold">
              {{ $t("global.preview") }}
              <MdiLoading v-if="loading" class="size-4 animate-spin" />
            </h2>
            <label class="flex items-center gap-2 text-xs text-muted-foreground">
              {{ $t("quick_labels.zoom") }}
              <input v-model.number="zoom" type="range" min="1" max="6" step="0.5" class="w-28" />
            </label>
          </div>
          <p v-if="error" class="text-sm text-destructive">{{ error }}</p>
          <p v-if="baseUrlUsed && labels.length" class="break-all text-xs text-muted-foreground">
            {{ $t("quick_labels.encoded_url") }}: <code>{{ labels[0]?.url }}</code>
          </p>
          <div class="flex max-h-[60vh] flex-wrap gap-4 overflow-auto rounded-md bg-muted p-4">
            <figure v-for="l in labels" :key="l.entityId" class="flex flex-col items-start gap-1">
              <img
                :src="svgSrc(l.svg)"
                :alt="l.name"
                class="bg-white shadow"
                :style="{ width: `${l.width * zoom}mm`, height: `${l.height * zoom}mm` }"
              />
              <figcaption class="text-xs text-muted-foreground">
                {{ l.width.toFixed(1) }} × {{ l.height.toFixed(1) }} mm
              </figcaption>
            </figure>
          </div>
        </Card>

        <Card class="flex flex-wrap gap-2 p-4">
          <Button :disabled="!labels.length" @click="print">
            <MdiPrinter class="mr-2 size-4" />
            {{ $t("quick_labels.print") }}
          </Button>
          <Button
            v-for="f in ['pdf', 'png', 'svg'] as const"
            :key="f"
            variant="outline"
            :disabled="!labels.length || busyFormat !== null"
            @click="download(f)"
          >
            <MdiLoading v-if="busyFormat === f" class="mr-2 size-4 animate-spin" />
            <MdiDownload v-else class="mr-2 size-4" />
            {{ f.toUpperCase() }}
          </Button>
          <p class="w-full text-xs text-muted-foreground">{{ $t("quick_labels.print_hint") }}</p>
        </Card>
      </div>
    </div>
  </BaseContainer>
</template>
