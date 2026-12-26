<template>
  <Dialog :dialog-id="DialogID.Scanner">
    <DialogScrollContent>
      <DialogHeader>
        <DialogTitle>
          {{ assignTarget ? t("external_code.scanner.assign_title", { name: assignTarget.name }) : t("scanner.title") }}
        </DialogTitle>
        <DialogDescription v-if="assignTarget">
          {{ t("external_code.scanner.assign_description") }}
        </DialogDescription>
      </DialogHeader>
      <div>
        <!-- Foreground text reads well on the light red box in every theme except
             "coffee", whose foreground is too dark there; it keeps the red text. -->
        <div
          v-if="errorMessage"
          class="mb-5 flex items-center gap-2 rounded-md border border-destructive bg-destructive/10 p-4 text-foreground [.theme-coffee_&]:text-destructive"
          role="alert"
        >
          <MdiAlertCircleOutline class="shrink-0 text-destructive" aria-hidden="true" />
          <span class="text-sm font-medium">{{ errorMessage }}</span>
        </div>

        <!-- External code already used by another entity (assign mode) -->
        <div
          v-if="conflict"
          class="mb-5 flex flex-col gap-2 rounded-md border border-destructive bg-destructive/10 p-4 text-sm [.theme-coffee_&]:text-destructive"
          role="alert"
        >
          <span>
            {{ t("external_code.field.conflict") }}
            <NuxtLink :to="entityPath(conflict)" class="font-medium underline" @click="closeDialog(DialogID.Scanner)">
              {{ conflict.name }}
            </NuxtLink>
          </span>
        </div>

        <!-- Unknown code: offer what to do with it -->
        <section
          v-if="unknownCode"
          class="mb-5 flex flex-col gap-3 rounded-md border border-primary/40 bg-primary/5 p-4 text-foreground"
          :aria-labelledby="unknownHeadingId"
        >
          <h3 :id="unknownHeadingId" class="text-sm font-medium">
            {{ t("external_code.scanner.unknown") }}
            <code class="ml-1 break-all rounded bg-background px-1 py-0.5 font-mono text-foreground">{{
              unknownCode
            }}</code>
          </h3>

          <div v-if="!assigning" class="flex flex-wrap gap-2">
            <Button ref="firstActionRef" size="sm" @click="createWithCode('item')">
              <MdiPackageVariant class="mr-1 size-4" aria-hidden="true" />
              {{ t("external_code.scanner.create_item") }}
            </Button>
            <Button size="sm" variant="outline" @click="createWithCode('location')">
              <MdiMapMarker class="mr-1 size-4" aria-hidden="true" />
              {{ t("external_code.scanner.create_location") }}
            </Button>
            <Button size="sm" variant="outline" @click="startAssigning">
              <MdiLinkVariant class="mr-1 size-4" aria-hidden="true" />
              {{ t("external_code.scanner.assign_existing") }}
            </Button>
            <Button size="sm" variant="ghost" @click="scanAgain">
              {{ t("external_code.scanner.scan_again") }}
            </Button>
          </div>

          <div v-else class="flex flex-col gap-2">
            <ItemSelector
              v-model="assignSelection"
              v-model:search="assignSearch.query.value"
              :label="t('external_code.scanner.assign_to')"
              :items="assignSearch.results.value"
              item-text="name"
              item-value="id"
              :is-loading="assignSearch.isLoading.value"
              :trigger-search="assignSearch.triggerSearch"
            />
            <div class="flex flex-wrap gap-2">
              <Button size="sm" :disabled="!assignSelection?.id || assignBusy" @click="assignToSelection">
                {{ t("external_code.scanner.assign") }}
              </Button>
              <Button size="sm" variant="ghost" @click="assigning = false">
                {{ t("global.cancel") }}
              </Button>
            </div>
          </div>
        </section>

        <div
          v-if="detectedBarcode"
          class="mb-5 flex flex-col items-center gap-2 rounded-md border border-accent-foreground bg-accent p-4 text-accent-foreground"
          role="alert"
        >
          <div class="flex">
            <MdiBarcode class="mr-2" />
            <span class="flex-1 text-center text-sm font-medium">
              {{ detectedBarcodeType }} {{ $t("scanner.barcode_detected_message") }}:
              <strong>{{ detectedBarcode }}</strong>
            </span>
          </div>

          <ButtonGroup>
            <Button :disabled="loading" type="submit" @click="fetchProduct(detectedBarcode)">
              {{ $t("scanner.barcode_fetch_data") }}
            </Button>
          </ButtonGroup>
        </div>
        <!-- eslint-disable-next-line tailwindcss/no-custom-classname -->
        <video ref="video" class="aspect-video w-full rounded-lg bg-muted shadow" poster="data:image/gif,AAAA" />
        <div class="mt-4 flex flex-col gap-3">
          <Select v-model="selectedSource">
            <SelectTrigger class="w-full" :aria-label="t('scanner.select_video_source')">
              <SelectValue :placeholder="t('scanner.select_video_source')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="source in sources" :key="source.deviceId" :value="source.deviceId">
                {{ source.label }}
              </SelectItem>
            </SelectContent>
          </Select>

          <!-- Manual entry: hardware scanners and devices without a camera -->
          <form v-if="externalCodesEnabled" class="flex flex-col gap-1.5" @submit.prevent="submitManual">
            <Label :for="manualInputId" class="px-1">{{ t("external_code.scanner.manual_label") }}</Label>
            <div class="flex gap-2">
              <Input
                :id="manualInputId"
                v-model="manualCode"
                class="font-mono"
                autocomplete="off"
                autocapitalize="off"
                spellcheck="false"
                :maxlength="EXTERNAL_CODE_MAX_LENGTH"
                :aria-invalid="manualError ? 'true' : undefined"
                :aria-describedby="manualError ? manualErrorId : undefined"
              />
              <Button type="submit" variant="secondary" :disabled="manualBusy || assignBusy || !manualCode.trim()">
                {{ t("external_code.scanner.manual_submit") }}
              </Button>
            </div>
            <p
              v-if="manualError"
              :id="manualErrorId"
              class="rounded-md border border-destructive bg-destructive/10 px-2 py-1 text-sm text-foreground [.theme-coffee_&]:text-destructive"
              role="alert"
            >
              {{ manualError }}
            </p>
          </form>

          <Button v-if="!assignTarget" variant="outline" class="w-full" @click="openArMode">
            <MdiCameraOutline class="mr-2" />
            {{ t("scanner_ar.ar_mode") }}
          </Button>
        </div>

        <p class="sr-only" role="status" aria-live="polite">{{ announcement }}</p>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>

<script setup lang="ts">
  import { computed, ref } from "vue";
  import { BarcodeFormat, type Result } from "@zxing/library";
  import { useI18n } from "vue-i18n";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import { Dialog, DialogDescription, DialogHeader, DialogScrollContent, DialogTitle } from "@/components/ui/dialog";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { Button, ButtonGroup } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { Label } from "@/components/ui/label";
  import { toast } from "@/components/ui/sonner";
  import ItemSelector from "~/components/Item/Selector.vue";
  import MdiBarcode from "~icons/mdi/barcode";
  import MdiAlertCircleOutline from "~icons/mdi/alert-circle-outline";
  import MdiCameraOutline from "~icons/mdi/camera-outline";
  import MdiPackageVariant from "~icons/mdi/package-variant";
  import MdiMapMarker from "~icons/mdi/map-marker";
  import MdiLinkVariant from "~icons/mdi/link-variant";
  import { useDialog } from "@/components/ui/dialog-provider";
  import type { EntityOut, EntitySummary } from "~~/lib/api/types/data-contracts";
  import { useEntityTypeStore } from "~~/stores/entityTypes";

  const { t } = useI18n();
  const api = useUserApi();
  const { activeDialog, openDialog, closeDialog, registerOpenDialogCallback } = useDialog();
  const open = computed(() => activeDialog && activeDialog.value === DialogID.Scanner);
  const { enabled: externalCodesEnabled, lookup } = useExternalCodes();
  const entityTypeStore = useEntityTypeStore();

  const video = ref<HTMLVideoElement>();
  const detectedBarcode = ref<string>("");
  const detectedBarcodeType = ref<string>("");

  // External code state (only used when the collection has the feature on)
  const assignTarget = ref<{ id: string; name: string } | null>(null);
  const unknownCode = ref("");
  const conflict = ref<EntityOut | null>(null);
  const assigning = ref(false);
  const assignSelection = ref<EntitySummary | null>(null);
  const manualCode = ref("");
  const manualBusy = ref(false);
  // Assignment writes still in flight. Not reset with the invocation: a write
  // that has started can't be cancelled, so it blocks further writes until it
  // is done.
  const assignWritesInFlight = ref(0);
  const assignBusy = computed(() => assignWritesInFlight.value > 0);
  // Counts finished assignment writes, so a lookup can tell that one finished
  // while it ran.
  let assignWritesDone = 0;
  const announcement = ref("");
  const firstActionRef = ref<{ $el?: HTMLElement } | null>(null);

  const idBase = useId();
  const manualInputId = `scanner-manual-${idBase}`;
  const manualErrorId = `scanner-manual-error-${idBase}`;
  // A problem with the typed code, shown at (and linked to) the manual input;
  // camera problems use errorMessage.
  const manualError = ref<string | null>(null);
  watch(manualCode, () => {
    manualError.value = null;
  });
  const unknownHeadingId = `scanner-unknown-${idBase}`;

  const assignSearch = useItemSearch(api, { immediate: false });

  const {
    sources,
    selectedSource,
    errorMessage,
    busy: loading,
    resume,
    handleError,
  } = useCodeScanner({
    video,
    active: open,
    onResult: (result: Result) => handleResult(result),
  });

  // The current scanner invocation. A new one starts when the dialog opens,
  // closes or the user scans again; async work checks after every await that
  // its invocation is still current, and otherwise does nothing (no
  // navigation, no toast, no closing, no state change).
  let invocation = 0;
  function newInvocation() {
    invocation++;
  }

  function resetState() {
    detectedBarcode.value = "";
    detectedBarcodeType.value = "";
    unknownCode.value = "";
    conflict.value = null;
    assigning.value = false;
    assignSelection.value = null;
    manualCode.value = "";
    announcement.value = "";
    // A lookup of the previous invocation may still run; it no longer blocks
    // this one (its finally leaves the flag alone). Writes still block, see
    // assignWritesInFlight.
    manualBusy.value = false;
    manualError.value = null;
  }

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.Scanner, params => {
      newInvocation();
      resetState();
      assignTarget.value = params?.assignTo ?? null;
    });
    onUnmounted(cleanup);
  });

  watch(open, isOpen => {
    if (!isOpen) {
      newInvocation();
      assignTarget.value = null;
      resetState();
    }
  });

  const fetchProduct = (barcode: string) => {
    openDialog(DialogID.ProductImport, { params: { barcode } });
  };

  const openArMode = () => {
    closeDialog(DialogID.Scanner);
    navigateTo("/scanner-ar");
  };

  function isProductBarcode(format: BarcodeFormat | undefined) {
    switch (format) {
      case BarcodeFormat.EAN_13:
      case BarcodeFormat.UPC_A:
      case BarcodeFormat.UPC_E:
      case BarcodeFormat.UPC_EAN_EXTENSION:
        return true;
      default:
        return false;
    }
  }

  /**
   * A product barcode: a 1D EAN/UPC symbol from the camera, or 8, 12 or 13
   * digits typed by a handheld scanner (which reports no symbology).
   */
  function looksLikeProductBarcode(code: string, format: BarcodeFormat | undefined) {
    // EAN-8 from the camera counts too, like 8 typed digits. (isProductBarcode
    // stays as it is: the scanner without external codes uses it.)
    if (format !== undefined) return isProductBarcode(format) || format === BarcodeFormat.EAN_8;
    return /^(\d{8}|\d{12,13})$/.test(code);
  }

  function showProductBarcode(code: string, format: BarcodeFormat | undefined) {
    detectedBarcode.value = code;
    if (format !== undefined && looksLikeProductBarcode(code, format)) {
      detectedBarcodeType.value = BarcodeFormat[format].replaceAll("_", "-");
    } else {
      // Typed by a handheld scanner: name the symbology by its length.
      detectedBarcodeType.value =
        ({ 8: "EAN-8", 12: "UPC-A", 13: "EAN-13" } as Record<number, string>)[code.length] ?? "";
    }
  }

  async function openIfKnown(code: string): Promise<"opened" | "unknown" | "error" | "stale"> {
    const mine = invocation;
    const found = await lookup(code);
    if (mine !== invocation) return "stale";
    if (found.status === "found") {
      announcement.value = t("external_code.scanner.found", { name: found.entity.name });
      closeDialog(DialogID.Scanner);
      navigateTo(entityPath(found.entity));
      return "opened";
    }
    if (found.status === "error") {
      handleError(new Error("external code lookup failed"));
      resume();
      return "error";
    }
    return "unknown";
  }

  async function handleResult(result: Result) {
    if (!externalCodesEnabled.value) {
      handleResultDefault(result);
      return;
    }
    await handleCode(result.getText(), result.getBarcodeFormat());
  }

  /** Scanner behaviour when external codes are off (unchanged from before). */
  function handleResultDefault(result: Result) {
    try {
      const url = parseScanResult(result.getText());
      if (!url || !url.pathname.startsWith("/")) {
        throw new Error(t("scanner.invalid_url"));
      }
      const sanitizedPath = url.pathname.replace(/[^a-zA-Z0-9-_/]/g, "");
      closeDialog(DialogID.Scanner);
      navigateTo(sanitizedPath);
    } catch (err) {
      // Check if it's a barcode for a new element
      const bcfmt = result.getBarcodeFormat();
      if (isProductBarcode(bcfmt)) {
        console.info("Barcode detected");
        detectedBarcode.value = result.getText();
        detectedBarcodeType.value = BarcodeFormat[bcfmt].replaceAll("_", "-");
      } else {
        handleError(err);
      }
      resume();
    }
  }

  /**
   * External codes on: a known code opens its entity, a Homebox label behaves
   * as before, anything else offers to create or link.
   */
  async function handleCode(raw: string, format?: BarcodeFormat, typed = false) {
    const mine = invocation;
    const code = normalizeExternalCode(raw);
    if (!code) {
      resume();
      return;
    }

    errorMessage.value = null;
    // A camera read doesn't clear a problem with the typed code.
    if (typed) manualError.value = null;
    conflict.value = null;
    detectedBarcode.value = "";
    // Problems with the code itself go to the manual input when it was typed.
    const showCodeProblem = (msg: string) => {
      if (typed) manualError.value = msg;
      else errorMessage.value = msg;
    };

    const homeboxLink = matchHomeboxLink(code);

    if (assignTarget.value) {
      if (homeboxLink) {
        // Homebox's own labels always open their page; they can't be codes.
        showCodeProblem(t("external_code.homebox_link_not_allowed"));
        resume();
        return;
      }
      if (externalCodeTooLong(code)) {
        showCodeProblem(t("external_code.too_long"));
        resume();
        return;
      }
      await assignCode(assignTarget.value.id, code);
      return;
    }

    // 1. Homebox labels and links: open them like the default scanner does,
    //    without asking the server first.
    if (homeboxLink) {
      closeDialog(DialogID.Scanner);
      navigateTo(homeboxLink.path);
      return;
    }

    // 2. Product barcodes: open the item if the code is stored as its
    //    external code, otherwise the default "barcode detected" box.
    if (looksLikeProductBarcode(code, format)) {
      // A failed lookup (shown as an error) shows neither a match nor a miss;
      // the product lookup doesn't depend on it, so it stays available.
      const known = await openIfKnown(code);
      if (known === "opened" || known === "stale" || mine !== invocation) return;
      showProductBarcode(code, format);
      resume();
      return;
    }

    // 3. Anything else: a known external code opens, otherwise offer to
    //    create or link. A code too long to store can't be either.
    if (externalCodeTooLong(code)) {
      showCodeProblem(t("external_code.too_long"));
      resume();
      return;
    }
    if ((await openIfKnown(code)) !== "unknown" || mine !== invocation) return;

    unknownCode.value = code;
    announcement.value = t("external_code.scanner.unknown_announcement", { code });
    // Keep the camera paused on this code until the user decides.
    await nextTick();
    if (mine !== invocation) return;
    firstActionRef.value?.$el?.focus();
  }

  async function assignCode(entityId: string, code: string) {
    const mine = invocation;
    // One assignment write at a time: a running one can't be undone, and a
    // lookup made while it runs (or that a write overtook) may not show its
    // result. The camera reads the code again once the write is done.
    if (assignBusy.value) {
      resume();
      return;
    }
    const writesBefore = assignWritesDone;
    const existing = await lookup(code);
    if (mine !== invocation) return;
    if (assignBusy.value || assignWritesDone !== writesBefore) {
      resume();
      return;
    }
    if (existing.status === "found") {
      if (existing.entity.id === entityId) {
        toast.info(t("external_code.toast.already_assigned"));
        closeDialog(DialogID.Scanner, { externalCode: code });
        return;
      }
      // Announced by the role="alert" box; no extra live-region text.
      conflict.value = existing.entity;
      resume();
      return;
    }
    if (existing.status === "error") {
      handleError(new Error("external code lookup failed"));
      resume();
      return;
    }

    let res;
    assignWritesInFlight.value++;
    try {
      res = await api.items.patch(entityId, { id: entityId, externalCode: code });
    } catch (err) {
      if (mine !== invocation) return;
      console.error("assigning external code failed", err);
      toast.error(t("external_code.toast.assign_failed"));
      resume();
      return;
    } finally {
      assignWritesInFlight.value--;
      assignWritesDone++;
    }
    if (mine !== invocation) return;
    if (res.error) {
      toast.error(res.status === 409 ? t("external_code.toast.conflict") : t("external_code.toast.assign_failed"));
      resume();
      return;
    }

    toast.success(t("external_code.toast.assigned"));
    closeDialog(DialogID.Scanner, { externalCode: code });
  }

  function createWithCode(baseType: "item" | "location") {
    const code = unknownCode.value;
    closeDialog(DialogID.Scanner);
    openDialog(DialogID.CreateEntity, { params: { baseType, externalCode: code } });
  }

  async function startAssigning() {
    const mine = invocation;
    try {
      await entityTypeStore.ensureFetched();
    } catch (err) {
      if (mine !== invocation) return;
      console.error("loading entity types failed", err);
      toast.error(t("external_code.toast.assign_unavailable"));
      return;
    }
    if (mine !== invocation) return;
    assignSearch.entityTypeIds.value = entityTypeStore.allTypes.map(et => et.id);
    assignSelection.value = null;
    assigning.value = true;
    void assignSearch.triggerSearch();
  }

  async function assignToSelection() {
    const target = assignSelection.value;
    if (!target?.id || !unknownCode.value || assignBusy.value) return;
    const code = unknownCode.value;
    const mine = invocation;
    assignWritesInFlight.value++;
    let res;
    try {
      res = await api.items.patch(target.id, { id: target.id, externalCode: code });
    } catch (err) {
      if (mine !== invocation) return;
      console.error("assigning external code failed", err);
      toast.error(t("external_code.toast.assign_failed"));
      return;
    } finally {
      assignWritesInFlight.value--;
      assignWritesDone++;
    }
    if (mine !== invocation) return;
    if (res.error) {
      toast.error(res.status === 409 ? t("external_code.toast.conflict") : t("external_code.toast.assign_failed"));
      return;
    }
    toast.success(t("external_code.toast.assigned"));
    closeDialog(DialogID.Scanner);
    navigateTo(entityPath(target));
  }

  function scanAgain() {
    newInvocation();
    resetState();
    resume();
  }

  async function submitManual() {
    if (manualBusy.value || assignBusy.value) return;
    // The typed code replaces whatever the camera is still working on: a
    // lookup of an earlier camera read is stale from here on.
    newInvocation();
    const mine = invocation;
    manualBusy.value = true;
    // Pause the camera while the typed code is handled; handleCode resumes it
    // when the dialog stays open on a result that needs no decision.
    loading.value = true;
    unknownCode.value = "";
    assigning.value = false;
    try {
      await handleCode(manualCode.value, undefined, true);
    } finally {
      if (mine === invocation) manualBusy.value = false;
    }
  }
</script>
