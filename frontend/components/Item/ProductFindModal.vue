<template>
  <!-- Search only: nothing here creates or changes an item. -->
  <Dialog :dialog-id="DialogID.ProductFind">
    <DialogScrollContent class="max-w-full gap-3 p-4 sm:max-w-lg sm:p-6">
      <DialogHeader>
        <DialogTitle>{{ $t("components.item.product_find.title") }}</DialogTitle>
      </DialogHeader>

      <form class="flex min-w-0 flex-col gap-2" @submit.prevent="check">
        <FormTextField
          v-model="input"
          :disabled="busy !== null"
          inputmode="numeric"
          :label="$t('components.item.product_lookup.product_barcode')"
        />
        <div class="flex gap-2">
          <Button type="button" variant="outline" class="flex-1" :disabled="busy !== null" @click="scan">
            <MdiBarcodeScan class="mr-2 size-5" aria-hidden="true" />
            {{ $t("components.item.product_lookup.scan") }}
          </Button>
          <Button v-if="busy" type="button" variant="destructive" class="flex-1" @click="cancel">
            <MdiLoading class="mr-2 animate-spin" />
            {{ $t("global.cancel") }}
          </Button>
          <Button v-else type="submit" class="flex-1">
            <MdiMagnify class="mr-2 size-5" aria-hidden="true" />
            {{ $t("components.item.product_find.check") }}
          </Button>
        </div>
      </form>

      <p v-if="busy" class="text-sm text-muted-foreground" role="status">
        {{ $t(`components.item.product_find.${busy}`) }}
      </p>
      <p v-if="errorMessage" class="rounded-md border border-destructive bg-destructive/10 p-3 text-sm" role="alert">
        {{ errorMessage }}
      </p>

      <template v-if="result">
        <p v-for="line in statusLines" :key="line" class="text-sm text-muted-foreground" role="status">
          {{ line }}
        </p>
        <Button v-if="result.external === 'disabled'" variant="outline" @click="enableAndCheck">
          {{ $t("components.item.product_lookup.enable") }}
        </Button>

        <ul v-if="result.matches.length" class="flex min-w-0 flex-col gap-2">
          <li v-for="match in result.matches" :key="match.item.id">
            <NuxtLink
              :to="`/item/${match.item.id}`"
              class="block min-w-0 rounded-lg border p-3 hover:bg-muted"
              @click="closeDialog(DialogID.ProductFind)"
            >
              <span class="flex items-start justify-between gap-2">
                <span class="min-w-0 break-words font-medium">{{ match.item.name }}</span>
                <Badge :variant="match.confidence === 'exact' ? 'default' : 'secondary'" class="shrink-0">
                  {{ $t(`components.item.product_find.confidence.${match.confidence}`) }}
                </Badge>
              </span>
              <span class="block text-sm text-muted-foreground">
                {{ $t("components.item.product_find.location") }}:
                {{ locationNames[match.item.id] ?? "…" }}
              </span>
              <span class="block text-sm text-muted-foreground">
                {{ $t("global.quantity") }}: {{ match.item.quantity }}
                <template v-if="match.item.archived"> · {{ $t("global.archived") }}</template>
              </span>
            </NuxtLink>
          </li>
        </ul>

        <Button v-else variant="secondary" @click="createItem">
          {{ $t("components.item.product_find.create") }}
        </Button>
      </template>
    </DialogScrollContent>
  </Dialog>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from "@/components/ui/dialog";
  import { Button } from "~/components/ui/button";
  import { Badge } from "~/components/ui/badge";
  import FormTextField from "@/components/Form/TextField.vue";
  import MdiBarcodeScan from "~icons/mdi/barcode-scan";
  import MdiLoading from "~icons/mdi/loading";
  import MdiMagnify from "~icons/mdi/magnify";
  import { parseProductBarcode, PRODUCT_BARCODE_FIELD, type ProductBarcode } from "~~/lib/product-barcode";
  import { findInventoryMatches, type InventoryCheck, type InventoryDeps } from "~~/lib/product-inventory";
  import type { EntitySummary } from "~~/lib/api/types/data-contracts";

  const { activeDialog, openDialog, closeDialog, registerOpenDialogCallback } = useDialog();
  const { t } = useI18n();
  const api = useUserApi();
  const { settings, lookup } = useProductLookup();

  const input = ref("");
  const busy = ref<"searching_local" | "searching_providers" | null>(null);
  const result = ref<Extract<InventoryCheck, { status: "done" }> | null>(null);
  const errorMessage = ref<string | null>(null);
  const locationNames = ref<Record<string, string>>({});
  let scanned: ProductBarcode | null = null;
  let searched: ProductBarcode | null = null;
  let pending: AbortController | null = null;

  const barcodeFromInput = () => (scanned && input.value === scanned.raw ? scanned : parseProductBarcode(input.value));

  function cancel() {
    pending?.abort();
    pending = null;
    busy.value = null;
  }

  function reset() {
    cancel();
    searched = null;
    result.value = null;
    errorMessage.value = null;
    locationNames.value = {};
  }

  // Results, and the create button, belong to the barcode they were found with.
  watch(input, () => {
    if (searched && barcodeFromInput()?.code !== searched.code) reset();
  });

  watch(
    activeDialog,
    dialog => {
      if (dialog !== DialogID.ProductFind) cancel();
    },
    { flush: "sync" }
  );

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.ProductFind, params => {
      reset();
      scanned = params?.barcode ?? null;
      input.value = scanned?.raw ?? "";
      if (scanned) void check();
    });
    onUnmounted(cleanup);
  });

  function inventory(signal: AbortSignal): InventoryDeps {
    async function itemsMatching(query: Parameters<typeof api.items.getAll>[0]): Promise<EntitySummary[]> {
      const { data, error } = await api.items.getAll({
        ...query,
        includeArchived: true,
        live: 1,
      });
      if (error || !Array.isArray(data?.items)) throw new Error("item search failed");
      return data.items;
    }

    return {
      async barcodeValues() {
        const { data, error } = await api.items.fields.getAllValues(PRODUCT_BARCODE_FIELD);
        if (error || !Array.isArray(data)) throw new Error("field value search failed");
        return data;
      },
      itemsByBarcode: values =>
        itemsMatching({
          fields: values.map(v => `${PRODUCT_BARCODE_FIELD}=${v}`),
        }),
      allItems: () => itemsMatching({}),
      lookup: code => lookup(code, signal, false),
    };
  }

  async function check() {
    reset();
    const barcode = barcodeFromInput();
    if (!barcode) {
      errorMessage.value = t("components.item.product_import.error_invalid_barcode");
      return;
    }

    const request = new AbortController();
    pending = request;
    busy.value = "searching_local";

    try {
      const found = await findInventoryMatches(barcode, inventory(request.signal), {
        // Read when used: consent can be withdrawn while the inventory is searched.
        get external() {
          return settings.value.external;
        },
        get providers() {
          return settings.value.providers.filter(p => p.enabled).length;
        },
        onExternal: () => {
          if (request === pending) busy.value = "searching_providers";
        },
      });
      if (request !== pending) return;
      if (found.status === "local-error") {
        errorMessage.value = t("components.item.product_find.local_error");
        return;
      }
      searched = barcode;
      result.value = found;
      void resolveLocations(
        found.matches.map(m => m.item),
        request
      );
    } catch (error) {
      console.debug(error);
    } finally {
      if (request === pending) busy.value = null;
    }
  }

  /** A list row only carries its own location; inherited ones need the item. */
  async function resolveLocations(items: EntitySummary[], request: AbortController) {
    for (const item of items) {
      let name = item.location?.name ?? (item.parent?.entityType?.isLocation ? item.parent.name : undefined);
      if (!name) {
        const detail = await api.items.getLive(item.id).catch(() => null);
        if (detail && !detail.error) name = detail.data.location?.name;
      }
      if (request !== pending) return;
      locationNames.value[item.id] = name ?? t("components.item.product_find.unknown_location");
    }
  }

  const statusLines = computed(() => {
    const found = result.value;
    if (!found) return [];
    const lines: string[] = [];
    if (found.external === "disabled") lines.push(t("components.item.product_find.external_disabled"));
    if (found.external === "no-providers") lines.push(t("components.item.product_lookup.no_providers"));
    if (found.problems.length) {
      const reasons = found.problems.map(p => t(`components.item.product_lookup.problem.${p}`)).join(", ");
      const key = found.products.length ? "partial" : "incomplete";
      lines.push(t(`components.item.product_lookup.${key}`, { reasons }));
    } else if (found.external === "searched" && !found.products.length) {
      lines.push(t("components.item.product_import.error_not_found"));
    }
    if (!found.matches.length) lines.push(t("components.item.product_find.none"));
    return lines;
  });

  function enableAndCheck() {
    settings.value = { ...settings.value, external: true };
    void check();
  }

  function scan() {
    openDialog(DialogID.Scanner, { params: { purpose: "inventory" } });
  }

  function createItem() {
    if (!searched) return;
    openDialog(DialogID.CreateEntity, {
      params: {
        baseType: "item",
        barcode: searched,
        product: result.value?.products[0],
      },
    });
  }
</script>
