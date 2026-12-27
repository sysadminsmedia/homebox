<template>
  <BaseModal :dialog-id="DialogID.CreateEntity">
    <template #title>
      <div class="flex items-center gap-2 text-nowrap">
        <span>Create</span>
        <EntitySelector
          :selected-entity-type="selectedEntityType?.id"
          :entity-types="menuFirst(entityTypes)"
          size="sm"
          @entity-type-changed="onEntityTypeChanged"
        />
      </div>
    </template>
    <template #header-actions>
      <div class="flex gap-2">
        <TooltipProvider :delay-duration="0">
          <!-- Template selector button (brings its own tooltip) -->
          <TemplateSelector v-model="selectedTemplate" compact @template-selected="handleTemplateSelected" />

          <ButtonGroup>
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
                <p>{{ $t("components.entity.create_modal.product_tooltip_scan_barcode") }}</p>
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
                <p>{{ $t("components.entity.create_modal.product_tooltip_input_barcode") }}</p>
              </TooltipContent>
            </Tooltip>
          </ButtonGroup>
        </TooltipProvider>
      </div>
    </template>

    <form class="flex min-w-0 flex-col gap-2" @submit.prevent="create()">
      <ParentSelector v-model="form.parent" />
      <ParentSelector
        v-if="offerStoredIn"
        v-model="form.storedIn"
        :label="$t('items.stored_in')"
        :placeholder="$t('items.stored_in_parent')"
      />

      <!-- Template Info Display - Collapsible banner with distinct styling -->
      <div v-if="templateData" class="rounded-lg border-l-4 border-l-primary bg-primary/5 p-3">
        <div class="flex items-start justify-between gap-2">
          <div class="flex flex-1 items-start gap-2">
            <MdiFileDocumentOutline class="mt-0.5 size-4 shrink-0 text-primary" />
            <div class="flex-1">
              <h4 class="text-sm font-medium text-foreground">
                {{ $t("components.template.using_template", { name: templateData.name }) }}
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
            <p v-if="templateData.description" class="text-foreground/80">{{ templateData.description }}</p>
            <div class="grid grid-cols-2 gap-x-4 gap-y-1">
              <div v-if="templateData.defaultName">
                <span class="font-medium">{{ $t("global.name") }}:</span> {{ templateData.defaultName }}
              </div>
              <div>
                <span class="font-medium">{{ $t("global.quantity") }}:</span> {{ templateData.defaultQuantity }}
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
        v-if="can.quantity"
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
      <FormTextArea
        v-model="form.description"
        :label="
          $t('components.entity.create_modal.entity_description', {
            type: t(selectedEntityType ? selectedEntityType.name : 'global.entity'),
          })
        "
        :max-length="1000"
      />
      <EntityFields :fields="definedFields" :definitions="definitions" />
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
    EntityCreate,
    EntityFieldData,
    EntityTemplateOut,
    EntityTemplateSummary,
    EntityTypeSummary,
  } from "~~/lib/api/types/data-contracts";
  import { useTagStore } from "~/stores/tags";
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
  import TemplateSelector from "~/components/Template/Selector.vue";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "~/components/ui/tooltip";
  import ParentSelector from "~/components/Entity/ParentSelector.vue";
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
  import EntitySelector from "~/components/Entity/Selector.vue";
  import {
    capabilitiesOf,
    createMenuKeys,
    defaultType,
    entityPath,
    invalidFields,
    menuFirst,
    splitFields,
  } from "~/lib/entities";
  import { useContainers } from "~~/composables/use-containers";
  import EntityFields from "~/components/Entity/Fields.vue";

  const { t } = useI18n();
  const { activeDialog, openDialog, closeDialog, registerOpenDialogCallback } = useDialog();

  const entityTypeStore = useEntityTypeStore();

  createMenuKeys.forEach((key, i) => {
    useDialogHotkey(DialogID.CreateEntity, { code: `Digit${key}`, shift: true }, () => {
      const type = entityTypeStore.menuTypes[i];
      return type ? { entityTypeId: type.id } : null;
    });
  });

  const api = useUserApi();

  const containers = useContainers();
  const treeStore = useEntityTreeStore();

  const tagStore = useTagStore();
  const tags = computed(() => tagStore.tags);

  const route = useRoute();

  const tagId = computed(() => {
    if (route.fullPath.includes("/tag/")) {
      return route.params.id;
    }
    return null;
  });

  const pageEntityId = computed(() => {
    if (route.path.startsWith("/entity/")) {
      return route.params.id as string;
    }
    return null;
  });

  const nameInput = ref<HTMLInputElement | null>(null);

  // Opening a new dialog invalidates earlier work, even before a template
  // request starts. Within one dialog, the newest template choice wins.
  let dialogGeneration = 0;
  let templateRequestGeneration = 0;
  const templateLoading = ref(false);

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
  const can = computed(() => capabilitiesOf(selectedEntityType.value));
  const definitions = computed(() => selectedEntityType.value?.fields ?? []);
  const definedFields = ref<EntityFieldData[]>([]);

  async function onEntityTypeChanged(typeId: string) {
    const et = entityTypes.value.find(t => t.id === typeId);
    selectedEntityType.value = et || null;

    // A template the user picked explicitly takes precedence over the entity
    // type's default template, so don't overwrite it when the type changes.
    if (templateUserSelected.value) {
      return;
    }

    if (!et?.defaultTemplateId) {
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
        if (!importedProduct && data.defaultName) form.name = data.defaultName;
        if (!importedProduct && data.defaultDescription) form.description = data.defaultDescription;
        applyTemplateParent(data);
        if (data.defaultTags && data.defaultTags.length > 0) {
          form.tags = data.defaultTags.map(l => l.id);
        }
        toast.success(t("components.template.toast.applied", { name: data.name }));
      }
    }
  }

  // "Create inside" already says where it goes
  let parentGiven = false;
  function applyTemplateParent(template: EntityTemplateOut) {
    if (template.defaultLocation && !parentGiven) {
      form.parent = template.defaultLocation;
    }
  }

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
  type EntityRef = { id: string; name: string };
  type CreatePhoto = PhotoPreview & { barcodeCover?: true };
  const form = reactive({
    parent: null as EntityRef | null,
    storedIn: null as EntityRef | null,
    name: "",
    quantity: 1,
    description: "",
    color: "",
    // Populated by the barcode product-import flow; passed through on create (#1578).
    manufacturer: "",
    modelNumber: "",
    fields: [] as EntityFieldData[],
    tags: [] as string[],
    photos: [] as CreatePhoto[],
  });

  // Imported values win over the template's, which win over the defaults
  function prefillFields() {
    const { defined } = splitFields(
      [...form.fields, ...((templateData.value?.fields ?? []) as unknown as EntityFieldData[])],
      definitions.value,
      true
    );
    definedFields.value = defined;
  }

  // Values typed so far carry over to the new type
  watch(definitions, (_, previous) => {
    const typed = definedFields.value.filter((f, i) => f.textValue !== "" && f.textValue !== previous[i]?.defaultValue);
    prefillFields();
    const { defined } = splitFields(typed, definitions.value);
    definedFields.value = definedFields.value.map((f, i) => (defined[i]?.textValue ? defined[i]! : f));
  });
  watch(templateData, prefillFields);

  // Every defined field is sent, a blank one keeps the template from filling it in
  function submittedFields() {
    return [...definedFields.value, ...splitFields(form.fields, definitions.value).freeForm];
  }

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
    if (!importedProduct && data.defaultName) {
      form.name = data.defaultName;
    }
    if (!importedProduct && data.defaultDescription) {
      form.description = data.defaultDescription;
    }
    // Pre-fill location if template has one and current form doesn't
    if (!form.parent) applyTemplateParent(data);
    // Pre-fill tags from template
    if (data.defaultTags && data.defaultTags.length > 0) {
      form.tags = data.defaultTags.map(l => l.id);
    }

    // Save template ID to localStorage for persistence
    localStorage.setItem(LAST_TEMPLATE_KEY, template.id);

    toast.success(t("components.template.toast.applied", { name: data.name }));
  }

  // The last used template is only for types with the sections templates fill in
  async function applyInitialTemplate() {
    if (can.value.identification && localStorage.getItem(LAST_TEMPLATE_KEY)) {
      await restoreLastTemplate();
    } else if (selectedEntityType.value?.defaultTemplateId) {
      await onEntityTypeChanged(selectedEntityType.value.id);
    }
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
    selectedTemplate.value = { id: data.id, name: data.name, description: data.description } as EntityTemplateSummary;
    templateData.value = data;
    templateUserSelected.value = true;
    form.quantity = data.defaultQuantity;
    if (data.defaultName) {
      form.name = data.defaultName;
    }
    if (data.defaultDescription) {
      form.description = data.defaultDescription;
    }
    applyTemplateParent(data);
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
  }

  function clearTemplate() {
    resetTemplateSelection();
    localStorage.removeItem(LAST_TEMPLATE_KEY);
  }

  const preparingForm = computed(() => templateLoading.value);

  // Something that belongs to one thing can be kept in another. Offered when
  // the parent isn't a place itself, the edit page always has it (#1688).
  const offerStoredIn = computed(() => {
    const parent = containers.value.find(c => c.id === form.parent?.id);
    return !!parent && capabilitiesOf(entityTypeStore.findById(parent.typeId)).needsParent;
  });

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
      resetTemplateSelection();
      const openingTemplateRequest = templateRequestGeneration;
      form.storedIn = null;
      if (params.parent || parentGiven) form.parent = params.parent ?? null;
      parentGiven = !!params.parent;
      // These values belong to the previous dialog invocation and must never
      // leak into a regular create or a later barcode import.
      form.fields = [];
      form.manufacturer = "";
      form.modelNumber = "";
      if (importedProduct) {
        form.name = "";
        form.description = "";
        form.tags = [];
      }
      importedProduct = !!params.product;
      const oldCover = form.photos.findIndex(photo => photo.barcodeCover);
      if (oldCover !== -1) deletePhotoAt(oldCover);

      try {
        await Promise.all([entityTypeStore.ensureFetched(), treeStore.ensureFetched()]);
      } catch (error) {
        console.error("Entity types fetch error:", error);
      }
      if (dialog !== dialogGeneration) return;

      const requested = entityTypeStore.findById(params.entityTypeId ?? "");
      const purpose = params.product ? "product" : params.parent ? "inside" : undefined;
      selectedEntityType.value = requested ?? defaultType(entityTypes.value, purpose);

      if (params.product) {
        form.name = params.product.item.name;
        form.description = params.product.item.description;
        // Carry the looked-up identifications into the create payload so the
        // created item isn't missing manufacturer/model (#1578).
        form.manufacturer = params.product.manufacturer ?? "";
        form.modelNumber = params.product.modelNumber ?? "";
        form.fields = params.product.fields ?? [];

        if (params.product.imageBase64) {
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
        prefillFields();
      } else if (openingTemplateRequest === templateRequestGeneration) {
        // A saved template must not override a newer deliberate choice.
        const restoring = applyInitialTemplate();
        const restoreRequest = templateRequestGeneration;
        await restoring;
        if (dialog !== dialogGeneration || restoreRequest !== templateRequestGeneration) return;
      }

      if (!importedProduct) prefillFields();

      // On the page of a place, new things go there
      const page = params.parent ? undefined : containers.value.find(c => c.id === pageEntityId.value);
      if (page && !capabilitiesOf(entityTypeStore.findById(page.typeId)).needsParent) {
        form.parent = page;
      }

      if (tagId.value) {
        form.tags = tags.value.filter(l => l.id === tagId.value).map(l => l.id);
      }
    });

    onUnmounted(cleanup);
  });

  async function create(close = true) {
    if (preparingForm.value) return;

    // An empty entityTypeId serializes to "" and fails UUID unmarshalling on the
    // backend, so block creation up front rather than firing a doomed request.
    if (!selectedEntityType.value?.id) {
      toast.error(t("components.entity.create_modal.toast.please_select_entity_type"));
      return;
    }

    if (can.value.needsParent && !form.parent) {
      toast.error(t("components.entity.create_modal.toast.please_select_parent"));
      return;
    }

    const invalid = invalidFields(definedFields.value, definitions.value);
    if (invalid.length > 0) {
      toast.error(t("components.entity.fields.invalid", { names: invalid.join(", ") }));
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

    loading.value = true;

    if (shift?.value) close = false;

    const dialog = dialogGeneration;
    const photos = [...form.photos];
    const placement = {
      parentId: form.parent?.id || null,
      locationId: (offerStoredIn.value && form.storedIn?.id) || null,
    };

    let error, data;

    if (templateData.value) {
      // If a template is selected, use the template creation endpoint
      const templateRequest = {
        ...placement,
        name: form.name,
        description: form.description,
        manufacturer: form.manufacturer,
        modelNumber: form.modelNumber,
        fields: submittedFields(),
        tagIds: form.tags,
        quantity: can.value.quantity ? form.quantity : 1,
        entityTypeId: selectedEntityType.value.id,
      };

      const result = await api.templates.createItem(templateData.value.id, templateRequest);
      error = result.error;
      data = result.data;
    } else {
      const out: EntityCreate = {
        ...placement,
        name: form.name,
        quantity: can.value.quantity ? form.quantity : 1,
        description: form.description,
        manufacturer: form.manufacturer,
        modelNumber: form.modelNumber,
        fields: submittedFields(),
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
      toast.info(t("components.entity.create_modal.toast.uploading_photos", { count: photos.length }));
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
          toast.error(t("components.entity.create_modal.toast.upload_failed", { photoName: photo.photoName }));
          console.error(attachError);
        }
      }
      if (uploadError) {
        toast.warning(t("components.entity.create_modal.toast.some_photos_failed", { count: photos.length }));
      } else {
        toast.success(t("components.entity.create_modal.toast.upload_success", { count: photos.length }));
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
    form.fields = [];
    form.photos = [];
    form.tags = [];
    resetTemplateSelection();
    prefillFields();
    focused.value = false;

    if (close) {
      closeDialog(DialogID.CreateEntity);
      navigateTo(entityPath(data.id));
    } else {
      // "Create and Add Another" keeps the dialog open, so the open-dialog
      // callback (which normally restores the persisted template) never
      // fires — re-apply it here so the selection isn't cleared (#1489).
      await applyInitialTemplate();
    }
  }

  function openQrScannerPage() {
    openDialog(DialogID.Scanner);
  }

  function openBarcodeDialog() {
    openDialog(DialogID.ProductImport);
  }
</script>
