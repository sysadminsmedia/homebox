<template>
  <BaseModal :dialog-id="DialogID.CreateEntity">
    <template #title>
      <div class="flex items-center gap-2 text-nowrap">
        <span>Create</span>
        <EntitySelector
          :selected-entity-type="selectedEntityType?.id"
          :entity-types="subItemCreate ? entityTypes.filter(t => !t.isLocation) : entityTypes"
          size="sm"
          @entity-type-changed="onEntityTypeChanged"
        />
      </div>
    </template>
    <template #header-actions>
      <div class="flex gap-2">
        <TooltipProvider :delay-duration="0">
          <!-- Template selector button (brings its own tooltip) -->
          <TemplateSelector
            v-if="!selectedEntityType?.isLocation"
            v-model="selectedTemplate"
            compact
            @template-selected="handleTemplateSelected"
          />

          <!-- Locations have no product barcode. -->
          <ButtonGroup v-if="!selectedEntityType?.isLocation">
            <Tooltip>
              <TooltipTrigger as-child>
                <Button
                  variant="outline"
                  :disabled="loading"
                  size="icon"
                  data-pos="start"
                  :aria-label="$t('components.entity.create_modal.product_tooltip_scan_barcode')"
                  @click="openQrScannerPage()"
                >
                  <MdiBarcodeScan class="size-5" aria-hidden="true" />
                </Button>
              </TooltipTrigger>
              <TooltipContent>
                <p>
                  {{ $t("components.entity.create_modal.product_tooltip_scan_barcode") }}
                </p>
              </TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger as-child>
                <Button
                  variant="outline"
                  :disabled="loading"
                  size="icon"
                  data-pos="end"
                  :aria-label="$t('components.entity.create_modal.product_tooltip_input_barcode')"
                  @click="openBarcodeDialog()"
                >
                  <MdiBarcode class="size-5" aria-hidden="true" />
                </Button>
              </TooltipTrigger>
              <TooltipContent>
                <p>
                  {{ $t("components.entity.create_modal.product_tooltip_input_barcode") }}
                </p>
              </TooltipContent>
            </Tooltip>
          </ButtonGroup>
        </TooltipProvider>
      </div>
    </template>

    <form class="flex min-w-0 flex-col gap-2" @submit.prevent="create()">
      <LocationSelector v-model="form.location" />

      <!-- Template Info Display - Collapsible banner with distinct styling -->
      <div v-if="templateData" class="rounded-lg border-l-4 border-l-primary bg-primary/5 p-3">
        <div class="flex items-start justify-between gap-2">
          <div class="flex flex-1 items-start gap-2">
            <MdiFileDocumentOutline class="mt-0.5 size-4 shrink-0 text-primary" />
            <div class="flex-1">
              <h4 class="text-sm font-medium text-foreground">
                {{
                  $t("components.template.using_template", {
                    name: templateData.name,
                  })
                }}
              </h4>
              <button
                type="button"
                class="mt-1 flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
                @click="showTemplateDetails = !showTemplateDetails"
              >
                <span v-if="!showTemplateDetails">{{ $t("components.template.show_defaults") }}</span>
                <span v-else>{{ $t("components.template.hide_defaults") }}</span>
                <MdiChevronDown class="size-4 transition-transform" :class="{ 'rotate-180': showTemplateDetails }" />
              </button>
            </div>
          </div>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            class="size-7 shrink-0"
            :aria-label="$t('components.entity.create_modal.clear_template')"
            @click="clearTemplate"
          >
            <MdiClose class="size-4" />
          </Button>
        </div>

        <!-- Collapsible details section -->
        <div v-if="showTemplateDetails" class="mt-3 border-t border-primary/20 pt-3">
          <div class="flex flex-col gap-2 text-xs text-muted-foreground">
            <p v-if="templateData.description" class="text-foreground/80">
              {{ templateData.description }}
            </p>
            <div class="grid grid-cols-2 gap-x-4 gap-y-1">
              <div v-if="templateData.defaultName">
                <span class="font-medium">{{ $t("global.name") }}:</span>
                {{ templateData.defaultName }}
              </div>
              <div>
                <span class="font-medium">{{ $t("global.quantity") }}:</span>
                {{ templateData.defaultQuantity }}
              </div>
              <div>
                <span class="font-medium">{{ $t("global.insured") }}:</span>
                {{ templateData.defaultInsured ? $t("global.yes") : $t("global.no") }}
              </div>
              <div v-if="templateData.defaultManufacturer">
                <span class="font-medium">{{ $t("components.template.form.manufacturer") }}:</span>
                {{ templateData.defaultManufacturer }}
              </div>
              <div v-if="templateData.defaultModelNumber">
                <span class="font-medium">{{ $t("components.template.form.model_number") }}:</span>
                {{ templateData.defaultModelNumber }}
              </div>
              <div v-if="templateData.defaultLifetimeWarranty">
                <span class="font-medium">{{ $t("components.template.form.lifetime_warranty") }}:</span>
                {{ $t("global.yes") }}
              </div>
              <div v-if="templateData.defaultLocation">
                <span class="font-medium">{{ $t("components.template.form.location") }}:</span>
                {{ templateData.defaultLocation.name }}
              </div>
            </div>
            <div v-if="templateData.defaultTags && templateData.defaultTags.length > 0" class="mt-1">
              <span class="font-medium">{{ $t("global.tags") }}:</span>
              {{ templateData.defaultTags.map((t: any) => t.name).join(", ") }}
            </div>
            <div v-if="templateData.defaultDescription" class="mt-1">
              <p class="font-medium">{{ $t("components.template.form.item_description") }}:</p>
              <p class="ml-2">{{ templateData.defaultDescription }}</p>
            </div>
            <div v-if="templateData.fields && templateData.fields.length > 0" class="mt-1">
              <p class="font-medium">{{ $t("components.template.form.custom_fields") }}:</p>
              <ul class="ml-4 flex list-none flex-col gap-1">
                <li v-for="field in templateData.fields" :key="field.id">
                  <span class="font-medium">{{ field.name }}:</span>
                  <span> {{ field.textValue || $t("components.template.empty_value") }}</span>
                </li>
              </ul>
            </div>
          </div>
        </div>
      </div>

      <ItemSelector
        v-if="subItemCreate"
        v-model="parent"
        v-model:search="query"
        :label="$t('components.entity.create_modal.parent_item')"
        :items="results"
        item-text="name"
        :no-results-text="$t('components.entity.create_modal.item_selector_no_results_text')"
        :is-loading="isLoading"
        :trigger-search="triggerSearch"
      />
      <FormTextField
        ref="nameInput"
        v-model="form.name"
        :trigger-focus="focused"
        :autofocus="true"
        :label="
          $t('components.entity.create_modal.entity_name', {
            type: selectedEntityType ? t(selectedEntityType.name) : '',
          })
        "
        :max-length="255"
        :min-length="1"
      />
      <FormTextField
        v-if="!selectedEntityType?.isLocation"
        v-model.number="form.quantity"
        :label="
          $t('components.entity.create_modal.entity_quantity', {
            type: t(selectedEntityType ? selectedEntityType.name : 'global.entity'),
          })
        "
        type="number"
        step="any"
        :min="0"
      />
      <FormTextField
        v-if="!selectedEntityType?.isLocation"
        v-model="form.barcode"
        inputmode="numeric"
        :label="$t('components.entity.create_modal.product_barcode')"
      />
      <FormTextArea
        v-model="form.description"
        :label="
          $t('components.entity.create_modal.entity_description', {
            type: t(selectedEntityType ? selectedEntityType.name : 'global.entity'),
          })
        "
        :max-length="1000"
      />
      <BoxCodeInput v-model="boxDraft" />
      <TagSelector v-model="form.tags" :tags="tags ?? []" />
      <PhotoUploader
        :label="
          $t('components.entity.create_modal.entity_photo', {
            type: t(selectedEntityType ? selectedEntityType.name : 'global.entity'),
          })
        "
        :button-label="$t('components.entity.create_modal.upload_photos')"
        :existing-count="form.photos.length"
        @selected="appendPhotos"
      />
      <div class="mt-4 flex flex-row-reverse">
        <ButtonGroup>
          <Button :disabled="loading || preparingForm" type="submit" class="group">
            <div class="relative mx-2">
              <div
                class="absolute inset-0 flex items-center justify-center transition-transform duration-300 group-hover:rotate-[360deg]"
              >
                <MdiPackageVariant class="size-5 group-hover:hidden" />
                <MdiPackageVariantClosed class="hidden size-5 group-hover:block" />
              </div>
            </div>
            {{ $t("global.create") }}
          </Button>
          <Button variant="outline" :disabled="loading || preparingForm" type="button" @click="create(false)">
            {{ $t("global.create_and_add") }}
          </Button>
        </ButtonGroup>
      </div>

      <PhotoUploaderPreview
        :photos="form.photos"
        @delete="deletePhotoAt"
        @rotate="rotatePhotoAt"
        @set-primary="setPrimaryPhotoAt"
      />
    </form>
  </BaseModal>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import { toast } from "@/components/ui/sonner";
  import { Button, ButtonGroup } from "~/components/ui/button";
  import BaseModal from "@/components/App/CreateModal.vue";
  import type {
    BarcodeProduct,
    EntityCreate,
    EntityFieldData,
    EntityTemplateOut,
    EntityTemplateSummary,
    EntityOut,
    EntitySummary,
    EntityTypeSummary,
  } from "~~/lib/api/types/data-contracts";
  import { useTagStore } from "~/stores/tags";
  import { useLocationStore } from "~~/stores/locations";
  import MdiBarcode from "~icons/mdi/barcode";
  import MdiBarcodeScan from "~icons/mdi/barcode-scan";
  import MdiPackageVariant from "~icons/mdi/package-variant";
  import MdiPackageVariantClosed from "~icons/mdi/package-variant-closed";
  import MdiFileDocumentOutline from "~icons/mdi/file-document-outline";
  import MdiChevronDown from "~icons/mdi/chevron-down";
  import MdiClose from "~icons/mdi/close";
  import { AttachmentTypes } from "~~/lib/api/types/non-generated";
  import { useDialog, useDialogHotkey } from "~/components/ui/dialog-provider";
  import TagSelector from "~/components/Tag/Selector.vue";
  import ItemSelector from "~/components/Item/Selector.vue";
  import TemplateSelector from "~/components/Template/Selector.vue";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "~/components/ui/tooltip";
  import LocationSelector from "~/components/Location/Selector.vue";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormTextArea from "~/components/Form/TextArea.vue";
  import PhotoUploader from "~/components/Form/PhotoUploader.vue";
  import PhotoUploaderPreview from "~/components/Form/PhotoUploaderPreview.vue";
  import {
    deletePhoto,
    dataURLtoFile,
    rotatePhotoPreview,
    setPrimaryPhoto,
    type PhotoPreview,
  } from "~/components/Form/photo-uploader";
  import { useEntityTypeStore } from "~~/stores/entityTypes";
  import {
    barcodesEquivalent,
    displaceTemplateBarcode,
    parseProductBarcode,
    PRODUCT_BARCODE_FIELD,
    PRODUCT_BARCODE_RAW_FIELD,
    setProductBarcode,
    type ProductBarcode,
  } from "~~/lib/product-barcode";
  import { mergeBlankOnly, type AutoFilled } from "~~/lib/product-merge";
  import EntitySelector from "~/components/Entity/Selector.vue";
  import BoxCodeInput from "~/components/Box/CodeInput.vue";
  import { draftFrom, overrideTemplate, pairError, resolveDraft, writeBoxCode } from "~~/lib/box-code/fields";

  const { t } = useI18n();
  const { activeDialog, openDialog, closeDialog, registerOpenDialogCallback } = useDialog();

  useDialogHotkey(DialogID.CreateEntity, { code: "Digit1", shift: true }, () => ({
    baseType: "item",
  }));
  useDialogHotkey(DialogID.CreateEntity, { code: "Digit2", shift: true }, () => ({
    baseType: "location",
  }));

  const entityTypeStore = useEntityTypeStore();

  const api = useUserApi();

  const locationsStore = useLocationStore();
  const locations = computed(() => locationsStore.allLocations);

  const tagStore = useTagStore();
  const tags = computed(() => tagStore.tags);

  const route = useRoute();

  const parent = ref();
  const { query, results, isLoading, triggerSearch } = useItemSearch(api, {
    immediate: false,
  });
  const subItemCreate = ref();

  const tagId = computed(() => {
    if (route.fullPath.includes("/tag/")) {
      return route.params.id;
    }
    return null;
  });

  const locationId = computed(() => {
    if (route.fullPath.includes("/location/")) {
      return route.params.id;
    }
    return null;
  });

  const itemId = computed(() => {
    if (route.fullPath.includes("/item/")) {
      return route.params.id;
    }
    return null;
  });

  const nameInput = ref<HTMLInputElement | null>(null);

  // Opening a new dialog invalidates earlier work, even before a template
  // request starts. Within one dialog, the newest template choice wins.
  let dialogGeneration = 0;
  let templateRequestGeneration = 0;
  const templateLoading = ref(false);
  const initializingParent = ref(false);

  function invalidateTemplateRequest() {
    templateRequestGeneration++;
    templateLoading.value = false;
  }

  watch(
    activeDialog,
    dialog => {
      if (dialog !== DialogID.CreateEntity) {
        dialogGeneration++;
        invalidateTemplateRequest();
        initializingParent.value = false;
      }
    },
    { flush: "sync" }
  );

  async function fetchTemplate(templateId: string) {
    const request = ++templateRequestGeneration;
    templateLoading.value = true;
    try {
      const result = await api.templates.get(templateId);
      return request === templateRequestGeneration ? result : null;
    } catch (error) {
      if (request !== templateRequestGeneration) return null;
      console.error("Template fetch error:", error);
      return { data: null, error: true };
    } finally {
      if (request === templateRequestGeneration) templateLoading.value = false;
    }
  }

  // Entity type selection
  const entityTypes = computed(() => entityTypeStore.allTypes);
  const selectedEntityType = ref<EntityTypeSummary | null>(null);

  async function onEntityTypeChanged(typeId: string) {
    const et = entityTypes.value.find(t => t.id === typeId);
    selectedEntityType.value = et || null;

    // A template the user picked explicitly takes precedence over the entity
    // type's default template, so don't overwrite it when the type changes.
    // (Locations don't use templates, so they still clear it below.)
    if (templateUserSelected.value && !et?.isLocation) {
      return;
    }

    // If the selected type has a default template and is not a location, auto-apply it
    if (et?.isLocation || !et?.defaultTemplateId || !et.defaultTemplate) {
      clearTemplate();
    } else {
      resetTemplateSelection();
      const result = await fetchTemplate(et.defaultTemplateId);
      if (result && !result.error && result.data) {
        const { data } = result;
        selectedTemplate.value = {
          id: data.id,
          name: data.name,
          description: data.description,
        } as EntityTemplateSummary;
        templateData.value = data;
        form.quantity = data.defaultQuantity;
        if (!importedProduct) applyTemplateText(data);
        applyTemplateBarcode(data);
        if (data.defaultLocation) {
          const found = locations.value.find(l => l.id === data.defaultLocation!.id);
          if (found) form.location = found;
        }
        if (data.defaultTags && data.defaultTags.length > 0) {
          form.tags = data.defaultTags.map(l => l.id);
        }
        toast.success(t("components.template.toast.applied", { name: data.name }));
      }
    }
  }

  const NO_PRODUCT = {
    item: { name: "", description: "" },
    manufacturer: "",
    modelNumber: "",
    fields: [],
  } as unknown as BarcodeProduct;

  const LAST_TEMPLATE_KEY = "homebox:lastUsedTemplate";

  const loading = ref(false);
  const focused = ref(false);
  const selectedTemplate = ref<EntityTemplateSummary | null>(null);
  const templateData = ref<EntityTemplateOut | null>(null);
  // Tracks whether the current template was chosen explicitly by the user (vs.
  // auto-applied from an entity type's default template). User selections win.
  const templateUserSelected = ref(false);
  const showTemplateDetails = ref(false);
  let importedProduct = false;
  // What a template or a lookup wrote, so a later lookup may replace it.
  let autoFilled: AutoFilled = {};
  // The last barcode a lookup put in the form; it remembers the original scan.
  let appliedBarcode: ProductBarcode | null = null;
  // The barcode text a lookup wrote into a blank field, so a later one may replace it.
  let autoBarcode = "";
  // The barcode the form got from the current template.
  let templateBarcode = "";
  // The barcode of the product whose details are in the form.
  let importedFor = "";
  // The default parent of a subitem is still to be loaded.
  let parentPending = false;

  /** Shows a template's barcode in the form, where it can be checked or cleared. */
  function applyTemplateBarcode(data: EntityTemplateOut | null) {
    if (form.barcode && form.barcode !== templateBarcode) return;
    form.barcode = templateBarcode = data?.fields?.find(f => f.name === PRODUCT_BARCODE_FIELD)?.textValue ?? "";
  }

  function applyTemplateText(data: EntityTemplateOut) {
    if (data.defaultName) form.name = autoFilled.name = data.defaultName;
    if (data.defaultDescription) form.description = autoFilled.description = data.defaultDescription;
  }
  type CreatePhoto = PhotoPreview & { barcodeCover?: true };
  const boxDraft = ref(draftFrom({ code: "", raw: "" }));
  const form = reactive({
    location: locations.value && locations.value.length > 0 ? locations.value[0] : ({} as EntityOut),
    parentId: null,
    name: "",
    quantity: 1,
    description: "",
    color: "",
    // Populated by the barcode product-import flow; passed through on create (#1578).
    manufacturer: "",
    modelNumber: "",
    barcode: "",
    fields: [] as EntityFieldData[],
    tags: [] as string[],
    photos: [] as CreatePhoto[],
  });

  async function handleTemplateSelected(template: EntityTemplateSummary | null) {
    if (!template) {
      clearTemplate();
      return;
    }

    templateData.value = null;
    templateUserSelected.value = true;
    showTemplateDetails.value = false;

    const result = await fetchTemplate(template.id);
    if (!result) return;
    if (result.error || !result.data) {
      resetTemplateSelection();
      toast.error(t("components.template.toast.load_failed"));
      return;
    }

    // Store template data for display and item creation.
    const { data } = result;
    templateData.value = data;

    // Pre-fill form with template defaults
    form.quantity = data.defaultQuantity;
    if (!importedProduct) applyTemplateText(data);
    applyTemplateBarcode(data);
    // Pre-fill location if template has one and current form doesn't
    if (data.defaultLocation && !form.location?.id) {
      const found = locations.value.find(l => l.id === data.defaultLocation!.id);
      if (found) {
        form.location = found;
      }
    }
    // Pre-fill tags from template
    if (data.defaultTags && data.defaultTags.length > 0) {
      form.tags = data.defaultTags.map(l => l.id);
    }

    // Save template ID to localStorage for persistence
    localStorage.setItem(LAST_TEMPLATE_KEY, template.id);

    toast.success(t("components.template.toast.applied", { name: data.name }));
  }

  async function restoreLastTemplate() {
    const lastTemplateId = localStorage.getItem(LAST_TEMPLATE_KEY);
    if (!lastTemplateId) return;

    // Load the template details
    const result = await fetchTemplate(lastTemplateId);
    if (!result) return;
    if (result.error || !result.data) {
      // Template might have been deleted, clear the stored ID
      localStorage.removeItem(LAST_TEMPLATE_KEY);
      return;
    }

    // Set the template. A restored template reflects the user's last explicit
    // choice, so treat it as user-selected for override purposes.
    const { data } = result;
    selectedTemplate.value = {
      id: data.id,
      name: data.name,
      description: data.description,
    } as EntityTemplateSummary;
    templateData.value = data;
    templateUserSelected.value = true;
    form.quantity = data.defaultQuantity;
    applyTemplateText(data);
    applyTemplateBarcode(data);
    // Pre-fill location if template has one
    if (data.defaultLocation) {
      const found = locations.value.find(l => l.id === data.defaultLocation!.id);
      if (found) {
        form.location = found;
      }
    }
    // Pre-fill tags from template
    if (data.defaultTags && data.defaultTags.length > 0) {
      form.tags = data.defaultTags.map(l => l.id);
    }
  }

  function resetTemplateSelection() {
    invalidateTemplateRequest();
    selectedTemplate.value = null;
    templateData.value = null;
    templateUserSelected.value = false;
    showTemplateDetails.value = false;
    form.quantity = 1;
    applyTemplateBarcode(null);
  }

  function clearTemplate() {
    resetTemplateSelection();
    localStorage.removeItem(LAST_TEMPLATE_KEY);
  }

  // The location belongs to a particular parent. Until the current parent's
  // lookup settles, comparing against the previous parent can drop an override.
  const inheritedLocation = ref<{
    parentId: string;
    locationId: string | null;
  } | null>(null);
  const preparingForm = computed(
    () =>
      templateLoading.value ||
      initializingParent.value ||
      (!!form.parentId && !selectedEntityType.value?.isLocation && inheritedLocation.value?.parentId !== form.parentId)
  );

  function resolveInheritedLocation(entity: EntityOut | EntitySummary | null | undefined): string | null {
    if (!entity) return null;
    const resolved = (entity as EntityOut).location?.id;
    if (resolved) return resolved;
    return entity.parent?.entityType?.isLocation ? entity.parent.id : null;
  }

  function resolveChildInheritedLocation(parent: EntitySummary, details?: EntityOut | null): string | null {
    const entity = details ?? parent;
    if (entity.entityType?.isLocation) return entity.id;
    if (entity.parent?.entityType?.isLocation) return entity.parent.id;
    // Children inherit from a location ancestor, not the parent's own override.
    return details?.locationId ? null : (details?.location?.id ?? null);
  }

  const resolvedParent = ref<EntityOut | null>(null);
  let parentLookup = 0;

  async function resolveParent(newParent: typeof parent.value) {
    const parentId = subItemCreate.value ? newParent?.id : null;
    form.parentId = parentId || null;

    const lookup = ++parentLookup;
    const dialog = dialogGeneration;

    if (!parentId) {
      inheritedLocation.value = null;
      return;
    }

    if (resolvedParent.value?.id === parentId) {
      inheritedLocation.value = {
        parentId,
        locationId: resolveChildInheritedLocation(newParent, resolvedParent.value),
      };
      return;
    }

    inheritedLocation.value = null;
    const result = await api.items.get(parentId).catch(error => ({ data: null, error }));
    if (lookup !== parentLookup || dialog !== dialogGeneration) return;

    const data = result.error ? null : result.data;
    if (data) {
      resolvedParent.value = data;
    } else {
      console.error("Parent item fetch error:", result.error);
    }
    // On a failed lookup, use only facts about this parent. With no known
    // inherited location, submission keeps the explicitly selected location.
    inheritedLocation.value = {
      parentId,
      locationId: resolveChildInheritedLocation(newParent, data),
    };
  }

  watch(parent, resolveParent, { immediate: true, flush: "sync" });

  const { shift } = useMagicKeys();
  function appendPhotos(photos: CreatePhoto[]) {
    form.photos.push(...photos);
  }

  function deletePhotoAt(index: number) {
    form.photos = deletePhoto(form.photos, index);
  }

  function setPrimaryPhotoAt(index: number) {
    form.photos = setPrimaryPhoto(form.photos, index);
  }

  async function rotatePhotoAt(index: number) {
    const photo = form.photos[index];
    if (!photo) return;

    try {
      const rotated = await rotatePhotoPreview(photo);
      if (form.photos[index] === photo) form.photos[index] = rotated;
    } catch (error) {
      toast.error(t("components.entity.create_modal.toast.rotate_process_failed"));
      console.error(error);
    }
  }

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.CreateEntity, async params => {
      const dialog = ++dialogGeneration;
      const draft = params.baseType === "item" && !!params.draft;
      const incoming = params.baseType === "item" && !!(params.product || params.barcode);
      const keptType = draft && !selectedEntityType.value?.isLocation ? selectedEntityType.value : null;
      // A lookup started from this form keeps what is in it.
      if (draft) invalidateTemplateRequest();
      else resetTemplateSelection();
      const openingTemplateRequest = templateRequestGeneration;
      initializingParent.value = false;
      let parentItemLocationId = null;
      // Coming back from a lookup, the form is still the same subitem, or not one.
      if (!draft) {
        subItemCreate.value = false;
        parent.value = {};
        resolvedParent.value = null;
        form.parentId = null;
        parentPending = params.baseType === "item" && !!params.subItem;
      }
      if (!draft) {
        // These values belong to the previous dialog invocation and must never
        // leak into a regular create or a later barcode import.
        form.fields = [];
        boxDraft.value = draftFrom({ code: "", raw: "" });
        form.manufacturer = "";
        form.modelNumber = "";
        // A looked-up product starts a new item, and nothing of an imported one
        // survives into the next.
        if (importedProduct || incoming) {
          form.name = "";
          form.description = "";
          form.tags = [];
          form.barcode = "";
          appliedBarcode = null;
          autoBarcode = "";
        }
        autoFilled = {};
        importedFor = "";
        importedProduct = incoming;
      } else {
        importedProduct ||= incoming;
      }
      // A confirmed cover stays with its draft until another product takes over.
      const otherProduct =
        params.baseType === "item" &&
        (!!params.product || (!!params.barcode && !!importedFor && params.barcode.code !== importedFor));
      if (!draft || otherProduct) {
        const oldCover = form.photos.findIndex(photo => photo.barcodeCover);
        if (oldCover !== -1) deletePhotoAt(oldCover);
      }

      if (params.baseType === "item") {
        selectedEntityType.value = keptType || entityTypes.value.find(t => !t.isLocation) || null;

        if (!draft) subItemCreate.value = params.subItem;

        if (parentPending && itemId.value) {
          const itemIdRead = typeof itemId.value === "string" ? (itemId.value as string) : itemId.value[0]!;
          initializingParent.value = true;
          const result = await api.items.get(itemIdRead).catch(error => {
            if (dialog === dialogGeneration) console.error("Parent item fetch error:", error);
            return null;
          });
          if (dialog !== dialogGeneration) return;
          initializingParent.value = false;
          parentPending = false;
          if (!result || result.error || !result.data) {
            toast.error(t("components.entity.create_modal.toast.failed_load_parent"));
            return;
          }

          // Do not replace a parent already chosen while the default was loading.
          if (!parent.value?.id) {
            const { data } = result;
            resolvedParent.value = data;
            parent.value = data;
            parentItemLocationId = resolveInheritedLocation(data);
          }
        } else if (draft && form.parentId && inheritedLocation.value?.parentId !== form.parentId) {
          // Leaving for the lookup dropped the answer about the chosen parent.
          void resolveParent(parent.value);
        }

        // Leaving for the lookup cancelled a template still loading.
        if (draft && selectedTemplate.value && !templateData.value) {
          await restoreDraftTemplate(selectedTemplate.value.id);
          if (dialog !== dialogGeneration) return;
        }

        if (params.product) {
          // Only blank fields are filled; manufacturer, model and custom fields
          // travel into the create payload with them (#1578).
          const merged = mergeBlankOnly(form, params.product, autoFilled);
          Object.assign(form, merged.form);
          autoFilled = merged.auto;
          importedFor = params.barcode?.code ?? "";

          if (params.attachImage && params.product.imageBase64) {
            appendPhotos([
              {
                photoName: "product_view.jpg",
                barcodeCover: true,
                fileBase64: params.product.imageBase64,
                primary: form.photos.length === 0,
                file: dataURLtoFile(params.product.imageBase64, "product_view.jpg"),
              },
            ]);
          }
        }

        if (params.barcode && applyBarcode(params.barcode) && !params.product) {
          // Another product's details must not travel under this barcode.
          if (importedFor && importedFor !== params.barcode.code) {
            const cleared = mergeBlankOnly(form, NO_PRODUCT, autoFilled);
            Object.assign(form, cleared.form);
            autoFilled = cleared.auto;
            importedFor = "";
          }
        }

        if (!params.product && !draft && openingTemplateRequest === templateRequestGeneration) {
          // A saved template must not override a newer deliberate choice.
          const restoring = restoreLastTemplate();
          const restoreRequest = templateRequestGeneration;
          await restoring;
          if (dialog !== dialogGeneration || restoreRequest !== templateRequestGeneration) return;
        }
      } else {
        selectedEntityType.value = entityTypes.value.find(t => t.isLocation) || null;
      }

      const locId = locationId.value ? locationId.value : parentItemLocationId;

      // A draft keeps its location, unless its parent has only now arrived.
      if (locId && !(draft && form.location?.id && !parentItemLocationId)) {
        const found = locations.value.find(l => l.id === locId);
        if (found) {
          form.location = found;
        }
      }

      if (tagId.value && !draft) {
        form.tags = tags.value.filter(l => l.id === tagId.value).map(l => l.id);
      }
    });

    onUnmounted(cleanup);
  });

  function applyBarcode(barcode: ProductBarcode) {
    const replaceable = !form.barcode.trim() || form.barcode === autoBarcode || form.barcode === templateBarcode;
    if (!replaceable && !barcodesEquivalent(form.barcode, barcode.code)) {
      toast.warning(t("components.entity.create_modal.toast.kept_barcode"));
      return false;
    }
    templateBarcode = "";
    autoBarcode = replaceable ? barcode.code : "";
    form.barcode = barcode.code;
    appliedBarcode = barcode;
    return true;
  }

  /** Reloads a template for a kept draft, without undoing anything the user did. */
  async function restoreDraftTemplate(templateId: string) {
    const result = await fetchTemplate(templateId);
    // Null means a newer choice replaced this request.
    if (!result) return;
    if (result.error || !result.data) {
      selectedTemplate.value = null;
      templateData.value = null;
      templateUserSelected.value = false;
      return;
    }
    const { data } = result;
    templateData.value = data;
    if (form.quantity === 1) form.quantity = data.defaultQuantity;
    applyTemplateBarcode(data);
    if (!form.name.trim() && data.defaultName) form.name = autoFilled.name = data.defaultName;
    if (!form.description.trim() && data.defaultDescription) {
      form.description = autoFilled.description = data.defaultDescription;
    }
  }

  async function create(close = true) {
    if (preparingForm.value) return;

    // An empty entityTypeId serializes to "" and fails UUID unmarshalling on the
    // backend, so block creation up front rather than firing a doomed request.
    if (!selectedEntityType.value?.id) {
      toast.error(t("components.entity.create_modal.toast.please_select_entity_type"));
      return;
    }

    // Items must live somewhere, but a top-level location has no parent, so the
    // parent location selector is optional when creating a location.
    if (!selectedEntityType.value?.isLocation && !form.location?.id) {
      toast.error(t("components.entity.create_modal.toast.please_select_location"));
      return;
    }

    if (loading.value) {
      toast.error(
        t("components.entity.create_modal.toast.already_creating", {
          type: t(selectedEntityType.value ? selectedEntityType.value.name : "global.entity"),
        })
      );
      return;
    }

    const boxPair = resolveDraft(boxDraft.value);
    const boxError = pairError(boxPair);
    if (boxError) {
      toast.error(t(`box_code.error.${boxError}`));
      return;
    }
    let fields = boxPair.code ? writeBoxCode(form.fields, boxPair) : form.fields;
    if (!selectedEntityType.value.isLocation && form.barcode.trim()) {
      const parsed = parseProductBarcode(form.barcode);
      if (!parsed) {
        toast.error(t("components.item.product_import.error_invalid_barcode"));
        return;
      }
      const templateRaw = templateData.value?.fields?.find(f => f.name === PRODUCT_BARCODE_RAW_FIELD)?.textValue ?? "";
      let raw = parsed.raw;
      if (appliedBarcode?.code === parsed.code) raw = appliedBarcode.raw;
      else if (parseProductBarcode(templateRaw)?.code === parsed.code) raw = templateRaw;
      fields = setProductBarcode(fields, parsed.code, raw);
    }

    loading.value = true;

    if (shift?.value) close = false;

    const dialog = dialogGeneration;
    const photos = [...form.photos];
    const isLocation = !!selectedEntityType.value?.isLocation;
    const chosenLocationId = form.location?.id || null;
    const parentId = form.parentId || chosenLocationId;
    // Keep an explicit override only when it differs from the parent's
    // inherited location, both with and without a template (#1688).
    const locationOverride =
      form.parentId && chosenLocationId !== inheritedLocation.value?.locationId ? chosenLocationId : null;

    let error, data;

    // If the selected entity type is a location, use the location creation endpoint
    if (isLocation) {
      const result = await api.items.createLocation({
        name: form.name,
        description: form.description,
        parentId: form.location?.id || null,
        entityTypeId: selectedEntityType.value?.id || "",
        quantity: 1,
        tagIds: form.tags,
        fields,
      });
      error = result.error;
      data = result.data;
    } else if (templateData.value) {
      // If a template is selected, use the template creation endpoint
      const templateRequest = {
        name: form.name,
        description: form.description,
        manufacturer: form.manufacturer,
        modelNumber: form.modelNumber,
        fields: displaceTemplateBarcode(
          overrideTemplate(fields, boxPair, templateData.value.fields),
          templateData.value.fields
        ),
        parentId: parentId as string,
        locationId: locationOverride,
        tagIds: form.tags,
        quantity: form.quantity,
        entityTypeId: selectedEntityType.value?.id || "",
      };

      const result = await api.templates.createItem(templateData.value.id, templateRequest);
      error = result.error;
      data = result.data;
    } else {
      const out: EntityCreate = {
        parentId,
        locationId: locationOverride,
        name: form.name,
        quantity: form.quantity,
        description: form.description,
        manufacturer: form.manufacturer,
        modelNumber: form.modelNumber,
        fields,
        tagIds: form.tags,
        entityTypeId: selectedEntityType.value?.id || "",
      };

      const result = await api.items.create(out);
      error = result.error;
      data = result.data;
    }

    if (error) {
      loading.value = false;
      toast.error(
        t("components.entity.create_modal.toast.create_failed", {
          type: t(selectedEntityType.value ? selectedEntityType.value.name : "global.entity"),
        })
      );
      return;
    }

    toast.success(
      t("components.entity.create_modal.toast.create_success", {
        type: t(selectedEntityType.value ? selectedEntityType.value.name : "global.entity"),
      })
    );

    if (photos.length > 0) {
      toast.info(
        t("components.entity.create_modal.toast.uploading_photos", {
          count: photos.length,
        })
      );
      let uploadError = false;
      for (const photo of photos) {
        const { error: attachError } = await api.items.attachments.add(
          data.id,
          photo.file,
          photo.photoName,
          AttachmentTypes.Photo,
          photo.primary
        );

        if (attachError) {
          uploadError = true;
          toast.error(
            t("components.entity.create_modal.toast.upload_failed", {
              photoName: photo.photoName,
            })
          );
          console.error(attachError);
        }
      }
      if (uploadError) {
        toast.warning(
          t("components.entity.create_modal.toast.some_photos_failed", {
            count: photos.length,
          })
        );
      } else {
        toast.success(
          t("components.entity.create_modal.toast.upload_success", {
            count: photos.length,
          })
        );
      }
    }

    loading.value = false;
    if (dialog !== dialogGeneration) return;

    importedProduct = false;
    form.name = "";
    form.description = "";
    form.color = "";
    form.manufacturer = "";
    form.modelNumber = "";
    form.barcode = "";
    appliedBarcode = null;
    autoBarcode = "";
    autoFilled = {};
    importedFor = "";
    form.fields = [];
    boxDraft.value = draftFrom({ code: "", raw: "" });
    form.photos = [];
    form.tags = [];
    resetTemplateSelection();
    focused.value = false;

    if (close) {
      closeDialog(DialogID.CreateEntity);
      if (isLocation) {
        navigateTo(`/location/${data.id}`);
      } else {
        navigateTo(`/item/${data.id}`);
      }
    } else if (!isLocation) {
      // "Create and Add Another" keeps the dialog open, so the open-dialog
      // callback (which normally restores the persisted template) never
      // fires — re-apply it here so the selection isn't cleared (#1489).
      await restoreLastTemplate();
    }
  }

  function openQrScannerPage() {
    openDialog(DialogID.Scanner, { params: { draft: true } });
  }

  function openBarcodeDialog() {
    const barcode = appliedBarcode?.code === form.barcode ? appliedBarcode : undefined;
    openDialog(DialogID.ProductImport, {
      params: { draft: true, barcode, input: form.barcode },
    });
  }
</script>
