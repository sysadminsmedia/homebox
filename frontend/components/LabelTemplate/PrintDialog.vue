<template>
  <BaseModal :dialog-id="DialogID.PrintLabelTemplate" hide-footer>
    <template #title>
      <div class="flex flex-col gap-0.5">
        <span>{{ $t("components.label_template.print_dialog.title") }}</span>
        <span class="text-sm font-normal text-muted-foreground">
          {{ subtitle }}
        </span>
      </div>
    </template>

    <div v-if="pending" class="flex items-center justify-center py-8">
      <div class="text-muted-foreground">{{ $t("global.loading") }}</div>
    </div>

    <div v-else-if="!templates || templates.length === 0" class="space-y-3 py-4 text-center">
      <p class="text-sm text-muted-foreground">{{ $t("components.label_template.print_dialog.no_templates") }}</p>
      <Button variant="outline" as-child>
        <NuxtLink to="/label-templates" @click="closeDialog(DialogID.PrintLabelTemplate)">
          {{ $t("components.label_template.print_dialog.create_template") }}
        </NuxtLink>
      </Button>
    </div>

    <div v-else class="space-y-4">
      <div class="grid gap-4 md:grid-cols-[260px_1fr]">
        <!-- Template picker -->
        <div class="space-y-2">
          <div class="flex items-center justify-between">
            <Label class="text-sm font-semibold">{{ $t("components.label_template.print_dialog.template") }}</Label>
            <NuxtLink
              to="/label-templates"
              class="text-xs text-muted-foreground hover:underline"
              @click="closeDialog(DialogID.PrintLabelTemplate)"
            >
              {{ $t("components.label_template.print_dialog.manage_templates") }}
            </NuxtLink>
          </div>
          <div role="radiogroup" class="max-h-72 space-y-2 overflow-y-auto pr-1">
            <button
              v-for="tpl in templates"
              :key="tpl.id"
              type="button"
              role="radio"
              :aria-checked="selectedTemplateId === tpl.id"
              class="flex w-full items-center gap-3 rounded-lg border p-2 text-left transition-colors hover:bg-muted/60"
              :class="selectedTemplateId === tpl.id ? 'border-primary bg-primary/5 ring-1 ring-primary' : ''"
              @click="selectedTemplateId = tpl.id"
            >
              <img
                :src="api.labelTemplates.getPreviewUrl(tpl.id)"
                alt=""
                class="h-10 w-20 shrink-0 rounded-sm bg-white object-cover object-left shadow"
                loading="lazy"
              />
              <span class="flex min-w-0 flex-col">
                <span class="truncate text-sm font-medium">{{ tpl.name }}</span>
                <span class="truncate text-xs text-muted-foreground">
                  {{ presetTitle(tpl.preset) || measurement.formatSize(tpl.width, tpl.height) }}
                  <template v-if="tpl.id === preferences.defaultTemplateId">
                    · {{ $t("components.label_template.default").toLowerCase() }}</template
                  >
                </span>
              </span>
            </button>
          </div>
        </div>

        <!-- Preview + quantities -->
        <div class="min-w-0 space-y-3">
          <div class="flex flex-col items-center gap-2 rounded-lg bg-muted/60 p-3">
            <div v-if="isLoadingPreview" class="flex h-36 items-center justify-center text-sm text-muted-foreground">
              {{ $t("components.label_template.print_dialog.loading_preview") }}
            </div>
            <img
              v-else-if="previewUrl"
              :src="previewUrl"
              alt=""
              class="max-h-48 max-w-full rounded-sm bg-white shadow"
            />
            <div v-else class="flex h-36 items-center justify-center text-sm text-muted-foreground">
              {{ $t("components.label_template.print_dialog.select_placeholder") }}
            </div>
            <span v-if="selectedTemplate" class="text-xs text-muted-foreground">
              {{
                $t("components.label_template.print_dialog.preview_of", {
                  size: measurement.formatSize(selectedTemplate.width, selectedTemplate.height),
                })
              }}
              <template v-if="isSheet"> · {{ $t("components.label_template.print_dialog.sheet_pdf_hint") }}</template>
            </span>
          </div>

          <table class="w-full table-fixed text-sm">
            <caption class="pb-1 text-left text-sm font-semibold">
              {{
                mode === "location"
                  ? $t("components.label_template.print_dialog.copies_per_location")
                  : $t("components.label_template.print_dialog.copies_per_item")
              }}
            </caption>
            <tbody>
              <tr v-for="id in currentIds" :key="id" class="border-t">
                <td class="truncate py-1.5 pr-2">{{ nameFor(id) }}</td>
                <td class="w-20 py-1.5 text-right">
                  <Input
                    :model-value="getQuantity(id)"
                    type="number"
                    min="1"
                    max="100"
                    class="h-8 w-16 text-center"
                    :aria-label="$t('components.label_template.print_dialog.copies')"
                    @update:model-value="setQuantity(id, Number($event))"
                  />
                </td>
              </tr>
              <tr class="border-t">
                <td class="py-1.5 text-muted-foreground">{{ $t("components.label_template.print_dialog.total") }}</td>
                <td class="py-1.5 text-right font-semibold">
                  {{ totalLabels }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- Destination -->
      <div class="space-y-2 border-t pt-3">
        <Label class="text-sm font-semibold">{{ $t("components.label_template.print_dialog.send_to") }}</Label>
        <div role="radiogroup" class="flex flex-wrap gap-2">
          <button
            v-for="dest in destinations"
            :key="dest.id"
            type="button"
            role="radio"
            :aria-checked="selectedDestination === dest.id"
            :disabled="dest.disabled"
            :title="dest.disabledReason"
            class="flex items-center gap-2 rounded-md border px-3 py-1.5 text-sm disabled:cursor-not-allowed disabled:opacity-50"
            :class="
              selectedDestination === dest.id ? 'border-primary bg-primary/5 font-medium ring-1 ring-primary' : ''
            "
            @click="selectedDestination = dest.id"
          >
            <component :is="dest.icon" class="size-4 text-muted-foreground" />
            <span>{{ dest.label }}</span>
          </button>
        </div>
        <p v-if="selectedDestinationInfo?.hint" class="text-xs text-muted-foreground">
          {{ selectedDestinationInfo.hint }}
        </p>
        <p v-if="ptouchProgress" class="text-xs font-medium" role="status">{{ ptouchProgress }}</p>
        <p v-if="!labelPrinting" class="text-xs text-muted-foreground">
          {{ $t("components.label_template.print_dialog.server_print_disabled_hint") }}
        </p>
      </div>

      <!-- Actions -->
      <div class="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
        <div class="flex flex-wrap gap-2">
          <Button variant="outline" :disabled="!selectedTemplateId || isBusy" @click="handleDownload">
            <MdiDownload class="mr-2 size-4" />
            {{
              isSheet || totalLabels > 1
                ? $t("components.label_template.print_dialog.download_pdf")
                : $t("components.label_template.print_dialog.download_png")
            }}
          </Button>
          <Button v-if="canShare" variant="outline" :disabled="!selectedTemplateId || isBusy" @click="handleShare">
            <MdiShareVariant class="mr-2 size-4" />
            {{
              preparedShare
                ? $t("components.label_template.print_dialog.share_now")
                : $t("components.label_template.print_dialog.share")
            }}
          </Button>
        </div>
        <div class="flex flex-wrap gap-2">
          <Button v-if="tapeMm && ptouch.supported" variant="outline" :disabled="isBusy" @click="handleAddToQueue">
            <MdiPlaylistPlus class="mr-2 size-4" />
            {{ $t("components.label_template.queue.add") }}
          </Button>
          <Button type="button" variant="outline" @click="handleCancel">
            {{ $t("global.cancel") }}
          </Button>
          <Button :disabled="!selectedTemplateId || isBusy" @click="handlePrint">
            <MdiLoading v-if="isBusy" class="mr-2 size-4 animate-spin" />
            <MdiPrinter v-else class="mr-2 size-4" />
            {{ printLabel }}
          </Button>
        </div>
      </div>
    </div>
  </BaseModal>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import MdiDownload from "~icons/mdi/download";
  import MdiPlaylistPlus from "~icons/mdi/playlist-plus";
  import MdiPrinter from "~icons/mdi/printer";
  import MdiShareVariant from "~icons/mdi/share-variant";
  import MdiLoading from "~icons/mdi/loading";
  import MdiDesktopClassic from "~icons/mdi/desktop-classic";
  import MdiLabel from "~icons/mdi/label-outline";
  import { Button } from "@/components/ui/button";
  import { Label } from "@/components/ui/label";
  import { Input } from "@/components/ui/input";
  import { useDialog, DialogID } from "@/components/ui/dialog-provider/utils";
  import BaseModal from "@/components/App/CreateModal.vue";
  import { PtouchError } from "~/lib/ptouch/driver";
  import { batchLabels } from "~/lib/ptouch/labels";
  import { canShareFiles, downloadBlob, shareFile } from "~/lib/share";

  type PrintMode = "item" | "location";
  const BROWSER = "_browser";
  const SERVER = "_server";
  const PTOUCH = "_ptouch";

  const { t } = useI18n();
  const measurement = useMeasurement();
  const api = useUserApi();
  const preferences = useViewPreferences();
  const { activeDialog, closeDialog, registerOpenDialogCallback } = useDialog();
  const { templates, pending } = useLabelTemplates();
  const { find: findPreset, title: presetTitle } = useLabelPresetLookup();
  const { printLabels, printLocationLabels } = useDirectPrint();
  const { labelPrinting } = useServerLabelPrinting();
  const ptouch = usePtouch();
  const queueLabels = useQueueLabels();
  const ptouchMessage = usePtouchMessage();

  const mode = ref<PrintMode>("item");
  const itemIds = ref<string[]>([]);
  const locationIds = ref<string[]>([]);
  const names = ref<Record<string, string>>({});
  const selectedTemplateId = ref<string>("");
  const selectedDestination = ref<string>(BROWSER);
  const isRendering = ref(false);
  const isSharing = ref(false);
  const isBusy = computed(() => isRendering.value || isSharing.value || ptouch.busy.value);

  const currentIds = computed(() => (mode.value === "item" ? itemIds.value : locationIds.value));

  const quantities = ref<Record<string, number>>({});
  const getQuantity = (id: string) => quantities.value[id] ?? 1;
  const setQuantity = (id: string, qty: number) => {
    quantities.value[id] = Math.max(1, Math.min(100, Number.isFinite(qty) ? Math.trunc(qty) : 1));
  };
  const totalLabels = computed(() => currentIds.value.reduce((sum, id) => sum + getQuantity(id), 0));

  /** ids repeated per quantity, so a rendered PDF carries the right number of copies */
  const expandedIds = computed(() => currentIds.value.flatMap(id => Array(getQuantity(id)).fill(id) as string[]));

  const selectedTemplate = computed(() => templates.value?.find(tpl => tpl.id === selectedTemplateId.value) ?? null);
  const isSheet = computed(() => findPreset(selectedTemplate.value?.preset)?.kind === "sheet");
  /** cassette width when the selected template is for P-touch tape */
  const tapeMm = computed(() => findPreset(selectedTemplate.value?.preset)?.tapeMm);

  const subtitle = computed(() => {
    const n = currentIds.value.length;
    const key = mode.value === "location" ? "locations" : "items";
    return t(`components.label_template.print_dialog.subtitle_${key}_${n === 1 ? "one" : "many"}`, { count: n });
  });
  const printLabel = computed(() =>
    t(`components.label_template.print_dialog.print_${totalLabels.value === 1 ? "one" : "many"}`, {
      count: totalLabels.value,
    })
  );

  function nameFor(id: string) {
    return names.value[id] ?? id;
  }

  // Resolve display names for the entities being printed
  async function loadNames(ids: string[]) {
    const missing = ids.filter(id => !names.value[id]);
    // A name that cannot be fetched falls back to the id; it must not stop anything.
    await Promise.allSettled(
      missing.map(async id => {
        const { data } = await api.items.get(id);
        if (data?.name) names.value[id] = data.name;
      })
    );
  }

  // --- destinations ---------------------------------------------------------
  interface Destination {
    id: string;
    label: string;
    icon: Component;
    disabled?: boolean;
    disabledReason?: string;
    hint?: string;
  }

  const destinations = computed<Destination[]>(() => {
    const list: Destination[] = [];
    if (tapeMm.value) {
      list.push({
        id: PTOUCH,
        label: t("components.label_template.print_dialog.ptouch"),
        icon: MdiLabel,
        disabled: !ptouch.supported,
        disabledReason: ptouch.supported ? undefined : t("components.label_template.print_dialog.ptouch_unsupported"),
        hint: ptouch.supported
          ? t("components.label_template.print_dialog.ptouch_hint", { width: tapeMm.value })
          : t("components.label_template.print_dialog.ptouch_unsupported"),
      });
    }
    if (labelPrinting.value) {
      // Server-side printing renders one label per page; sheets go out as PDF.
      const disabled = isSheet.value;
      list.push({
        id: SERVER,
        label: t("components.label_template.print_dialog.label_printer"),
        icon: MdiPrinter,
        disabled,
        disabledReason: disabled ? t("components.label_template.print_dialog.printer_not_for_sheets") : undefined,
        hint: disabled ? undefined : t("components.label_template.print_dialog.label_printer_hint"),
      });
    }
    list.push({
      id: BROWSER,
      label: t("components.label_template.print_dialog.this_browser"),
      icon: MdiDesktopClassic,
    });
    return list;
  });

  const selectedDestinationInfo = computed(() => destinations.value.find(d => d.id === selectedDestination.value));

  /** Where a newly selected template prints unless the user says otherwise. */
  function preferredDestination() {
    if (tapeMm.value && ptouch.supported) return PTOUCH;
    return labelPrinting.value && !isSheet.value ? SERVER : BROWSER;
  }

  watch(tapeMm, () => {
    selectedDestination.value = preferredDestination();
  });

  // Fall back to the browser when the chosen destination cannot take this template
  watch([isSheet, destinations], () => {
    if (!selectedDestinationInfo.value || selectedDestinationInfo.value.disabled) {
      selectedDestination.value = BROWSER;
    }
  });

  // --- preview ----------------------------------------------------------------
  const previewUrl = ref<string | null>(null);
  const isLoadingPreview = ref(false);

  /** What to render from; a running print job keeps the one it started with. */
  const renderSource = () => ({ templateId: selectedTemplateId.value, mode: mode.value });

  async function renderBlob(format: "png" | "pdf", ids: string[], source = renderSource()): Promise<Blob> {
    const body = { format, pageSize: "Letter", showCutGuides: false, canvasData: "", skipLabels: 0 };
    return source.mode === "location"
      ? api.labelTemplates.renderLocations(source.templateId, { ...body, locationIds: ids })
      : api.labelTemplates.render(source.templateId, { ...body, itemIds: ids });
  }

  async function updatePreview() {
    if (previewUrl.value) {
      URL.revokeObjectURL(previewUrl.value);
      previewUrl.value = null;
    }
    const firstId = currentIds.value[0];
    if (!selectedTemplateId.value || !firstId) return;

    isLoadingPreview.value = true;
    try {
      const blob = await renderBlob("png", [firstId]);
      previewUrl.value = URL.createObjectURL(blob);
    } catch {
      previewUrl.value = api.labelTemplates.getPreviewUrl(selectedTemplateId.value);
    } finally {
      isLoadingPreview.value = false;
    }
  }

  watch([selectedTemplateId, currentIds], updatePreview);

  // --- actions ----------------------------------------------------------------
  /** A single label as PNG, a sheet or several as PDF. */
  async function renderFile(): Promise<File> {
    const pdf = isSheet.value || totalLabels.value > 1;
    const blob = await renderBlob(pdf ? "pdf" : "png", pdf ? expandedIds.value : currentIds.value);
    return new File([blob], `labels-${Date.now()}.${pdf ? "pdf" : "png"}`, {
      type: pdf ? "application/pdf" : "image/png",
    });
  }

  async function handleDownload() {
    if (!selectedTemplateId.value || currentIds.value.length === 0) return;
    isRendering.value = true;
    try {
      const file = await renderFile();
      downloadBlob(file, file.name);
      toast.success(t("components.label_template.toast.downloaded"));
      closeDialog(DialogID.PrintLabelTemplate);
    } catch {
      toast.error(t("components.label_template.toast.render_failed"));
    } finally {
      isRendering.value = false;
    }
  }

  // --- OS share sheet ---------------------------------------------------------
  const canShare = canShareFiles([
    new File([""], "label.png", { type: "image/png" }),
    new File([""], "labels.pdf", { type: "application/pdf" }),
  ]);
  /** A rendered file waiting for a second tap, because rendering outlasted the first. */
  const preparedShare = shallowRef<File | null>(null);
  let shareToken = 0;

  /** Whatever was rendered, or is being rendered, no longer matches the dialog. */
  function discardShare() {
    shareToken++;
    preparedShare.value = null;
  }

  watch(
    [selectedTemplateId, mode, () => expandedIds.value.join(), () => activeDialog.value],
    discardShare,
    // at once, so a change is seen before an in-flight render resumes
    { flush: "sync" }
  );

  async function handleShare() {
    if (!selectedTemplateId.value || currentIds.value.length === 0) return;
    const token = shareToken;
    let file = preparedShare.value;
    if (!file) {
      isRendering.value = true;
      try {
        file = await renderFile();
      } catch {
        toast.error(t("components.label_template.toast.render_failed"));
        return;
      } finally {
        isRendering.value = false;
      }
      if (token !== shareToken) return;
    }

    isSharing.value = true;
    try {
      const outcome = await shareFile(file, file.name);
      if (token !== shareToken) return;
      if (outcome === "blocked") {
        preparedShare.value = file;
        toast.info(t("components.label_template.print_dialog.share_ready"));
      } else if (outcome !== "cancelled") {
        if (outcome === "unsupported") {
          downloadBlob(file, file.name);
          toast.success(t("components.label_template.toast.downloaded"));
        }
        closeDialog(DialogID.PrintLabelTemplate);
      }
    } finally {
      isSharing.value = false;
    }
  }

  async function handlePrint() {
    if (!selectedTemplateId.value || currentIds.value.length === 0) return;
    if (selectedDestination.value === SERVER) return handleServerPrint();
    if (selectedDestination.value === PTOUCH) return handlePtouchPrint();
    return handleBrowserPrint();
  }

  async function handleBrowserPrint() {
    isRendering.value = true;
    try {
      const pdf = isSheet.value || totalLabels.value > 1;
      const blob = await renderBlob(pdf ? "pdf" : "png", pdf ? expandedIds.value : currentIds.value);
      const url = URL.createObjectURL(blob);
      const printWindow = window.open(url, "_blank");
      if (printWindow) {
        printWindow.onload = () => printWindow.print();
      }
      toast.success(t("components.label_template.toast.printed"));
      closeDialog(DialogID.PrintLabelTemplate);
    } catch {
      toast.error(t("components.label_template.toast.render_failed"));
    } finally {
      isRendering.value = false;
    }
  }

  // --- P-touch over WebUSB ----------------------------------------------------
  const ptouchProgress = ref("");
  let ptouchAbort: AbortController | undefined;

  async function handlePtouchPrint() {
    const needed = tapeMm.value;
    if (!needed) return;
    // The dialog stays usable while printing, so fix the design and ids now.
    const source = renderSource();
    const ids = [...expandedIds.value];

    let device;
    try {
      // First, while the click still counts as a user gesture.
      device = await ptouch.chooseDevice();
    } catch {
      return; // the user closed the device chooser
    }

    const labels = batchLabels(ids, id => renderBlob("png", [id], source));
    const total = labels.length;
    const progress = (label: number) => t("components.label_template.print_dialog.ptouch_progress", { label, total });

    ptouchAbort = new AbortController();
    ptouchProgress.value = progress(1);
    try {
      const result = await ptouch.printLabels({
        device,
        labels,
        tapeMm: needed,
        signal: ptouchAbort.signal,
        onProgress: printed => {
          ptouchProgress.value = progress(Math.min(printed + 1, total));
        },
      });
      if (result.cancelled) {
        toast.info(t("components.label_template.ptouch_error.cancelled", { printed: result.printed, total }));
      } else {
        toast.success(t("components.label_template.toast.printed"));
        closeDialog(DialogID.PrintLabelTemplate);
      }
    } catch (error) {
      const message = ptouchMessage(error, needed);
      const count =
        total > 1 && error instanceof PtouchError
          ? t("components.label_template.ptouch_error.count", { printed: error.printed, total })
          : "";
      // The underlying reason, for reporting a problem: the message above is general.
      const detail =
        error instanceof PtouchError ? `${error.message} (${error.sent} B sent, ${error.received} B received)` : "";
      console.warn("P-touch print failed", error);
      toast.error([message, count].filter(Boolean).join(" "), { description: detail, duration: 30_000 });
    } finally {
      ptouchProgress.value = "";
      ptouchAbort = undefined;
    }
  }

  async function handleAddToQueue() {
    // Fixed now: the dialog can be reused while the names load.
    const templateId = selectedTemplateId.value;
    const kind = mode.value;
    const picked = currentIds.value.map(id => ({ id, copies: getQuantity(id) }));
    if (!templateId || !picked.length) return;
    closeDialog(DialogID.PrintLabelTemplate);
    await loadNames(picked.map(p => p.id));
    queueLabels(picked.map(({ id, copies }) => ({ templateId, kind, entityId: id, name: nameFor(id), copies })));
  }

  function handleCancel() {
    // While printing, Cancel stops the batch and leaves the dialog to report it.
    if (ptouchAbort) ptouchAbort.abort();
    else closeDialog(DialogID.PrintLabelTemplate);
  }

  watch(activeDialog, dialog => {
    if (dialog !== DialogID.PrintLabelTemplate) ptouchAbort?.abort();
  });

  async function handleServerPrint() {
    isRendering.value = true;
    try {
      const withQty = currentIds.value.map(id => ({ id, quantity: getQuantity(id) }));
      const result =
        mode.value === "location"
          ? await printLocationLabels(selectedTemplateId.value, withQty)
          : await printLabels(selectedTemplateId.value, withQty);

      if (result?.success) {
        toast.success(result.message || t("components.label_template.toast.print_sent", { count: result.labelCount }));
        closeDialog(DialogID.PrintLabelTemplate);
      } else {
        toast.error(result?.message || t("components.label_template.toast.print_failed"));
      }
    } catch {
      toast.error(t("components.label_template.toast.print_failed"));
    } finally {
      isRendering.value = false;
    }
  }

  onMounted(() => {
    registerOpenDialogCallback(DialogID.PrintLabelTemplate, params => {
      if (params.locationIds && params.locationIds.length > 0) {
        mode.value = "location";
        locationIds.value = params.locationIds;
        itemIds.value = [];
      } else {
        mode.value = "item";
        itemIds.value = params.itemIds || [];
        locationIds.value = [];
      }

      quantities.value = {};
      discardShare();
      if (previewUrl.value) {
        URL.revokeObjectURL(previewUrl.value);
        previewUrl.value = null;
      }

      // Pre-select the user's default template, else the first one
      const available = templates.value ?? [];
      const preferred = available.find(tpl => tpl.id === preferences.value.defaultTemplateId);
      selectedTemplateId.value = preferred?.id ?? available[0]?.id ?? "";

      selectedDestination.value = preferredDestination();

      void loadNames(currentIds.value);
    });
  });

  onBeforeUnmount(() => {
    if (previewUrl.value) URL.revokeObjectURL(previewUrl.value);
  });
</script>
