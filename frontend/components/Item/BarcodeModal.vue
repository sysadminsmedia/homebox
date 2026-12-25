<template>
  <Dialog :dialog-id="DialogID.ProductImport">
    <DialogScrollContent class="max-w-full gap-3 p-4 sm:max-w-xl sm:p-6 lg:max-w-3xl">
      <DialogHeader>
        <DialogTitle>{{ $t("components.item.product_import.title") }}</DialogTitle>
      </DialogHeader>

      <template v-if="!rows">
        <!-- Foreground text reads well on the light red box in every theme except
             "coffee", whose foreground is too dark there; it keeps the red text. -->
        <div
          v-if="errorMessage"
          class="flex items-center gap-2 rounded-md border border-destructive bg-destructive/10 p-4 text-foreground [.theme-coffee_&]:text-destructive"
          role="alert"
        >
          <MdiAlertCircleOutline class="shrink-0 text-destructive" aria-hidden="true" />
          <span class="text-sm font-medium">{{ errorMessage }}</span>
        </div>

        <div class="flex min-w-0 flex-col gap-2 sm:flex-row sm:items-end">
          <FormTextField
            v-model="input"
            :disabled="searching"
            class="min-w-0 sm:flex-1"
            inputmode="numeric"
            :label="$t('components.item.product_import.barcode')"
            @keyup.enter="retrieveProductInfo()"
          />
          <div class="flex gap-2">
            <Button variant="outline" class="h-10 flex-1" :disabled="searching" @click="scan">
              <MdiBarcodeScan class="mr-2 size-5" aria-hidden="true" />
              {{ $t("components.item.product_lookup.scan") }}
            </Button>
            <Button
              :variant="searching ? 'destructive' : 'default'"
              class="h-10 flex-1"
              @click="searching ? cancelLookup() : retrieveProductInfo()"
            >
              <MdiLoading v-if="searching" class="mr-2 animate-spin" />
              <MdiBarcode v-else class="mr-2 size-5" aria-hidden="true" />
              {{ searching ? $t("global.cancel") : $t("components.item.product_import.search_item") }}
            </Button>
          </div>
        </div>

        <div v-if="!settings.external" class="rounded-md border bg-muted p-3 text-sm">
          <p class="mb-2">{{ $t("components.item.product_lookup.consent") }}</p>
          <Button size="sm" @click="enableLookups">{{ $t("components.item.product_lookup.enable") }}</Button>
        </div>
        <p v-else-if="!settings.images" class="text-xs text-muted-foreground">
          {{ $t("components.item.product_lookup.images_off") }}
          <NuxtLink to="/profile" class="underline" @click="closeDialog(DialogID.ProductImport)">
            {{ $t("menu.profile") }}
          </NuxtLink>
        </p>

        <p v-if="notice" class="text-sm text-muted-foreground" role="status">
          {{ notice }}
        </p>

        <ul v-if="products?.length" class="grid min-w-0 gap-2 sm:grid-cols-2">
          <li
            v-for="(p, index) in products"
            :key="index"
            class="min-w-0 rounded-lg border p-2"
            :class="{
              'border-primary ring-2 ring-primary': selected === index,
            }"
          >
            <button
              type="button"
              class="flex w-full min-w-0 items-start gap-3 text-left"
              :aria-pressed="selected === index"
              @click="selectProduct(index)"
            >
              <img v-if="p.imageBase64" :src="p.imageBase64" class="size-16 shrink-0 rounded object-contain" alt="" />
              <span class="min-w-0 flex-1 break-words">
                <span class="block text-sm font-medium">{{ p.item.name }}</span>
                <span v-if="p.manufacturer" class="block text-xs text-muted-foreground">
                  {{ $t("items.manufacturer") }}: {{ p.manufacturer }}
                </span>
                <span v-if="p.modelNumber" class="block text-xs text-muted-foreground">
                  {{ $t("items.model_number") }}: {{ p.modelNumber }}
                </span>
              </span>
            </button>
            <div class="mt-1 text-xs">
              <a
                v-if="p.search_engine_name === 'discogs.com'"
                class="underline"
                :href="discogsSourceURL(p)"
                target="_blank"
                rel="noopener noreferrer"
              >
                Data provided by Discogs.
              </a>
              <a
                v-else
                class="underline"
                :href="'https://' + p.search_engine_name"
                target="_blank"
                rel="noopener noreferrer"
              >
                {{ p.search_engine_name }}
              </a>
            </div>
          </li>
        </ul>

        <label v-if="!edit && selectedProduct?.imageBase64" class="flex items-center gap-2 text-sm">
          <Checkbox v-model="attachImage" />
          {{ $t("components.item.product_lookup.attach_image") }}
        </label>

        <DialogFooter class="gap-2">
          <template v-if="edit">
            <Button type="button" variant="outline" :disabled="!barcodeFromInput" @click="compare(null)">
              {{ $t("components.item.product_lookup.use_barcode_only") }}
            </Button>
            <Button type="button" :disabled="!selectedProduct" @click="compare(selectedProduct)">
              {{ $t("components.item.product_lookup.compare") }}
            </Button>
          </template>
          <template v-else>
            <!-- A scan is worth keeping even when no lookup is possible. -->
            <Button type="button" variant="outline" :disabled="!barcodeFromInput" @click="useBarcodeOnly">
              {{ $t("components.item.product_lookup.use_barcode_only") }}
            </Button>
            <Button type="button" :disabled="!selectedProduct" @click="createItem">
              {{ $t("components.item.product_import.import_selected") }}
            </Button>
          </template>
        </DialogFooter>
      </template>

      <template v-else>
        <p class="text-sm text-muted-foreground">
          {{ rows.length ? $t("components.item.product_lookup.choose") : $t("components.item.product_lookup.same") }}
        </p>
        <ul class="flex min-w-0 flex-col gap-2">
          <li v-for="row in rows" :key="row.id" class="min-w-0 rounded-lg border p-2">
            <label class="flex min-w-0 items-start gap-3">
              <Checkbox v-model="row.selected" class="mt-1" />
              <span class="min-w-0 flex-1 break-words text-sm">
                <span class="block font-medium">{{ rowLabel(row) }}</span>
                <span class="block text-muted-foreground">
                  {{ $t("components.item.product_lookup.current") }}:
                  {{ row.current || $t("components.item.product_lookup.empty") }}
                </span>
                <span class="block">{{ $t("components.item.product_lookup.new") }}: {{ row.next }}</span>
              </span>
            </label>
          </li>
        </ul>
        <label v-if="comparedImage" class="flex min-w-0 items-center gap-3 text-sm">
          <Checkbox v-model="attachImage" />
          <img :src="comparedImage" class="size-16 shrink-0 rounded object-contain" alt="" />
          <span>{{ $t("components.item.product_lookup.attach_image_now") }}</span>
        </label>
        <DialogFooter class="gap-2">
          <Button type="button" variant="outline" @click="rows = null">{{ $t("global.back") }}</Button>
          <Button type="button" :disabled="!attachImage && !rows.some(r => r.selected)" @click="apply">
            {{ $t("components.item.product_lookup.apply") }}
          </Button>
        </DialogFooter>
      </template>
    </DialogScrollContent>
  </Dialog>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { DialogID, type ProductEditRequest } from "@/components/ui/dialog-provider/utils";
  import { Button } from "~/components/ui/button";
  import { Checkbox } from "~/components/ui/checkbox";
  import type { BarcodeProduct } from "~~/lib/api/types/data-contracts";
  import { useDialog } from "~/components/ui/dialog-provider";
  import MdiAlertCircleOutline from "~icons/mdi/alert-circle-outline";
  import MdiBarcode from "~icons/mdi/barcode";
  import MdiBarcodeScan from "~icons/mdi/barcode-scan";
  import MdiLoading from "~icons/mdi/loading";
  import { Dialog, DialogFooter, DialogHeader, DialogScrollContent, DialogTitle } from "@/components/ui/dialog";
  import FormTextField from "@/components/Form/TextField.vue";
  import { parseProductBarcode, type ProductBarcode } from "~~/lib/product-barcode";
  import type { LookupProblem } from "~~/lib/product-lookup";
  import { diffProduct, type DiffRow } from "~~/lib/product-merge";

  const { activeDialog, openDialog, closeDialog, registerOpenDialogCallback } = useDialog();
  const { t, te } = useI18n();
  const { settings, lookup } = useProductLookup();

  const searching = ref(false);
  const input = ref("");
  const products = ref<BarcodeProduct[] | null>(null);
  const selected = ref(-1);
  const attachImage = ref(false);
  const errorMessage = ref<string | null>(null);
  const notice = ref<string | null>(null);
  const rows = ref<DiffRow[] | null>(null);
  const edit = shallowRef<ProductEditRequest | null>(null);
  const comparedImage = ref<string | null>(null);
  let comparedBarcode: ProductBarcode | null = null;
  // Reactive: a scan may repeat the typed digits and still mean another symbology.
  const scanned = shallowRef<ProductBarcode | null>(null);
  let draft = false;
  let pendingLookup: AbortController | null = null;

  /** The scanner's own reading (which knows a UPC-E) while the text is unchanged. */
  const barcodeFromInput = computed(() =>
    scanned.value && input.value === scanned.value.raw ? scanned.value : parseProductBarcode(input.value)
  );
  /** The barcode the listed products were looked up with. */
  const searched = shallowRef<ProductBarcode | null>(null);
  const selectedProduct = computed(() => products.value?.[selected.value] ?? null);

  // A listed product belongs to the barcode it was looked up with.
  watch(input, () => {
    if (searched.value && barcodeFromInput.value?.code !== searched.value.code) reset();
  });

  function cancelLookup() {
    pendingLookup?.abort();
    pendingLookup = null;
    searching.value = false;
  }

  watch(
    activeDialog,
    dialog => {
      if (dialog !== DialogID.ProductImport) cancelLookup();
    },
    { flush: "sync" }
  );

  function reset() {
    cancelLookup();
    searched.value = null;
    selected.value = -1;
    attachImage.value = false;
    errorMessage.value = null;
    notice.value = null;
    products.value = null;
    rows.value = null;
  }

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.ProductImport, params => {
      reset();
      scanned.value = params?.barcode ?? null;
      input.value = params?.barcode?.raw ?? params?.input ?? "";
      draft = !!params?.draft;
      edit.value = params?.edit ?? null;
      // Without consent the panel asks first; nothing is sent until then.
      if (input.value && settings.value.external) void retrieveProductInfo();
    });

    onUnmounted(cleanup);
  });

  function enableLookups() {
    settings.value = { ...settings.value, external: true };
    if (input.value) void retrieveProductInfo();
  }

  function scan() {
    const request = edit.value;
    const keepDraft = draft;
    openDialog(DialogID.Scanner, {
      params: {
        purpose: "select",
        onSelect: (barcode: ProductBarcode) =>
          openDialog(DialogID.ProductImport, {
            params: { barcode, draft: keepDraft, edit: request ?? undefined },
          }),
      },
    });
  }

  function problemText(problems: LookupProblem[]) {
    return problems.map(p => t(`components.item.product_lookup.problem.${p}`)).join(", ");
  }

  async function retrieveProductInfo() {
    if (searching.value) return;
    reset();

    const barcode = barcodeFromInput.value;
    if (!barcode) {
      errorMessage.value = t("components.item.product_import.error_invalid_barcode");
      return;
    }
    if (!settings.value.external) return;
    if (!settings.value.providers.some(p => p.enabled)) {
      notice.value = t("components.item.product_lookup.no_providers");
      return;
    }

    const request = new AbortController();
    pendingLookup = request;
    searching.value = true;

    try {
      const { products: found, problems } = await lookup(barcode.code, request.signal, settings.value.images);
      if (request !== pendingLookup) return;
      searched.value = barcode;
      products.value = found;
      if (!found.length) {
        errorMessage.value = problems.length
          ? t("components.item.product_lookup.incomplete", {
              reasons: problemText(problems),
            })
          : t("components.item.product_import.error_not_found");
      } else if (problems.length) {
        notice.value = t("components.item.product_lookup.partial", {
          reasons: problemText(problems),
        });
      }
    } catch (error) {
      // Only a cancelled request rejects.
      console.debug(error);
    } finally {
      if (request === pendingLookup) {
        pendingLookup = null;
        searching.value = false;
      }
    }
  }

  function selectProduct(index: number) {
    selected.value = selected.value === index ? -1 : index;
    // Consent to one product's image never carries over to another.
    attachImage.value = false;
  }

  function discogsSourceURL(product: BarcodeProduct) {
    const id = product.fields?.find(field => field.name === "Discogs Release ID")?.textValue;
    return id && /^[1-9][0-9]*$/.test(id) ? `https://www.discogs.com/release/${id}` : "https://www.discogs.com";
  }

  function createItem() {
    const product = selectedProduct.value;
    if (!product) return;
    openDialog(DialogID.CreateEntity, {
      params: {
        baseType: "item",
        product,
        barcode: searched.value ?? undefined,
        attachImage: attachImage.value,
        draft,
      },
    });
  }

  function useBarcodeOnly() {
    const barcode = barcodeFromInput.value;
    if (!barcode) return;
    openDialog(DialogID.CreateEntity, {
      params: { baseType: "item", barcode, draft },
    });
  }

  function compare(product: BarcodeProduct | null) {
    const barcode = product ? searched.value : barcodeFromInput.value;
    if (!edit.value || !barcode) return;
    comparedBarcode = barcode;
    comparedImage.value = product?.imageBase64 || null;
    attachImage.value = false;
    rows.value = diffProduct(edit.value.current, product, barcode);
  }

  function rowLabel(row: DiffRow) {
    if (row.kind === "field") return row.key;
    if (row.kind === "barcode") return t("components.item.product_lookup.product_barcode");
    const key = `items.${row.key === "modelNumber" ? "model_number" : row.key}`;
    return te(key) ? t(key) : row.key;
  }

  function apply() {
    if (!edit.value || !rows.value || !comparedBarcode) return;
    edit.value.onApply({
      rows: rows.value,
      barcode: comparedBarcode,
      image: attachImage.value && comparedImage.value ? comparedImage.value : undefined,
    });
    closeDialog(DialogID.ProductImport);
  }
</script>
