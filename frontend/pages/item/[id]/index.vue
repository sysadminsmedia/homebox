<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import type { AnyDetail, Detail, Details } from "~~/components/global/DetailsSection/types";
  import { filterZeroValues } from "~~/components/global/DetailsSection/types";
  import { itemWrites } from "~~/lib/serial-queue";
  import type { EntityOut, ItemAttachment } from "~~/lib/api/types/data-contracts";
  import MdiPackageVariant from "~icons/mdi/package-variant";
  import MdiPlus from "~icons/mdi/plus";
  import MdiMinus from "~icons/mdi/minus";
  import MdiArchive from "~icons/mdi/archive";
  import MdiArchiveArrowUp from "~icons/mdi/archive-arrow-up";
  import MdiDelete from "~icons/mdi/delete";
  import MdiPlusBoxMultipleOutline from "~icons/mdi/plus-box-multiple-outline";
  import MdiContentSaveEdit from "~icons/mdi/content-save-edit";
  import MdiDotsVertical from "~icons/mdi/dots-vertical";
  import MdiMapMarkerOutline from "~icons/mdi/map-marker-outline";
  import MdiCrosshairsGps from "~icons/mdi/crosshairs-gps";
  import { Separator } from "@/components/ui/separator";
  import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
  } from "@/components/ui/dropdown-menu";
  import {
    Breadcrumb,
    BreadcrumbItem,
    BreadcrumbLink,
    BreadcrumbList,
    BreadcrumbSeparator,
  } from "@/components/ui/breadcrumb";
  import { Button, ButtonGroup } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { Label } from "@/components/ui/label";
  import { Switch } from "@/components/ui/switch";
  import { Card } from "@/components/ui/card";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import BaseContainer from "@/components/Base/Container.vue";
  import ItemImageDialog from "~/components/Item/ImageDialog.vue";
  import ItemPdfDialog from "~/components/Item/PdfDialog.vue";
  import ItemVideoDialog from "~/components/Item/VideoDialog.vue";
  import ItemVideoUploadDialog from "~/components/Item/VideoUploadDialog.vue";
  import ItemAttachmentUploadControls from "~/components/Item/AttachmentUploadControls.vue";
  import { isVideoAttachment } from "~/lib/attachments/media";
  import { withAdded } from "~/lib/attachments/upload";
  import ItemDuplicateSettings from "~/components/Item/DuplicateSettings.vue";
  import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import TagChip from "~/components/Tag/Chip.vue";
  import DateTime from "~/components/global/DateTime.vue";
  import PageQRCode from "~/components/global/PageQRCode.vue";
  import LabelTemplatePrintButton from "~/components/LabelTemplate/PrintButton.vue";
  import Markdown from "~/components/global/Markdown.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import { isManagedName, splitManaged } from "~~/lib/box-code/fields";
  import CopyText from "@/components/global/CopyText.vue";
  import DetailsSection from "~/components/global/DetailsSection/DetailsSection.vue";
  import ItemAttachmentsList from "~/components/Item/AttachmentsList.vue";
  import ItemViewSelectable from "~/components/Item/View/Selectable.vue";

  const { t } = useI18n();

  const { openDialog, closeDialog } = useDialog();

  definePageMeta({
    middleware: ["auth"],
  });

  const route = useRoute();
  const api = useUserApi();

  const itemId = computed<string>(() => route.params.id as string);
  const preferences = useViewPreferences();

  const temporaryDuplicateSettings = ref<DuplicateSettings>({
    copyMaintenance: preferences.value.duplicateSettings.copyMaintenance,
    copyAttachments: preferences.value.duplicateSettings.copyAttachments,
    copyCustomFields: preferences.value.duplicateSettings.copyCustomFields,
    copyPrefixOverride: preferences.value.duplicateSettings.copyPrefixOverride,
  });

  // By route record: the URL may carry a trailing slash, query or fragment.
  const hasNested = computed<boolean>(() => route.matched.length > 1);

  // Created here, in the page that stays mounted across the item's tabs, and
  // before the first fetch, which reads it.
  const uploader = useAttachmentUploader(itemId);

  /**
   * Makes a request answering with the item, keeping any file stored while it
   * was pending: the answer may have been written before that file was.
   */
  async function keepingUploads<R extends { error: boolean; data: EntityOut }>(request: () => Promise<R>): Promise<R> {
    const seq = uploader.stored.value?.seq ?? 0;
    const response = await request();
    if (!response.error) {
      const missed = uploader.storedSince(seq, response.data.id);
      response.data = { ...response.data, attachments: withAdded(response.data.attachments, missed) };
    }
    return response;
  }

  const unavailable = useUnavailableOffline(() => refresh());
  const { data: item, refresh } = useAsyncData(itemId.value, async () => {
    const result = await keepingUploads(() => api.items.get(itemId.value));
    if (unavailable(result)) return;
    const { data, error } = result;
    if (error) {
      toast.error(t("items.toast.failed_load_item"));
      navigateTo("/home");
      return;
    }
    return data;
  });
  // Changes and reloads each replace the whole item, so they must not overlap.
  const reload = () => itemWrites.run(() => refresh());
  onMounted(reload);

  // By route record: the URL may carry a trailing slash or a query.
  const isEditing = computed(() => route.matched.some(record => record.path.endsWith("/edit")));
  watch(isEditing, (editing, wasEditing) => {
    if (wasEditing && !editing) {
      reload();
    }
  });
  // queued like the other reloads, so it cannot undo a change that is being saved
  onPageRefresh(() => {
    const id = itemId.value;
    return itemWrites.run(async () => {
      const shown = item.value;
      const data = unwrap(await api.items.get(id));
      if (itemId.value === id && item.value === shown) {
        item.value = data;
      }
    });
  });

  watch(uploader.stored, upload => {
    if (upload && item.value?.id === upload.itemId) {
      item.value = { ...item.value, attachments: withAdded(item.value.attachments, [upload.attachment]) };
    }
  });

  // A change can wait its turn until after the page is left, which clears `item`, so it carries its
  // target and only shows the result if that is still listed here.
  function adjustQuantity(amount: number) {
    const id = item.value?.id;
    if (id) {
      return itemWrites.run(() => patchQuantity(id, amount));
    }
  }

  async function patchQuantity(id: string, amount: number) {
    let current = item.value?.id === id ? item.value : undefined;
    if (!current) {
      const resp = await api.items.get(id).catch(() => null);
      if (!resp || resp.error) {
        toast.error(t("items.toast.failed_adjust_quantity"));
        return;
      }
      current = resp.data;
    }

    const newQuantity = current.quantity + amount;
    if (newQuantity < 0) {
      toast.error(t("items.toast.quantity_cannot_negative"));
      return;
    }

    // A dropped connection rejects rather than returning an error.
    const resp = await keepingUploads(() => api.items.patch(id, { id, quantity: newQuantity })).catch(() => null);

    if (!resp || resp.error) {
      toast.error(t("items.toast.failed_adjust_quantity"));
      return;
    }

    if (resp.data && item.value?.id === id) {
      item.value = resp.data;
    }
  }

  const archiving = ref(false);
  // The edit form saves its own copy of the item, which would undo a change made behind its back.
  const canArchive = computed(() => !isEditing.value);

  async function setArchived(archived: boolean) {
    const id = item.value?.id;
    if (!id || archiving.value) {
      return;
    }

    archiving.value = true;
    try {
      await itemWrites.run(() => patchArchived(id, archived));
    } finally {
      archiving.value = false;
    }
  }

  async function patchArchived(id: string, archived: boolean) {
    // A dropped connection rejects rather than returning an error.
    const resp = await keepingUploads(() => api.items.patch(id, { id, archived })).catch(() => null);
    if (!resp || resp.error) {
      toast.error(t(archived ? "items.toast.failed_archive_item" : "items.toast.failed_restore_item"));
      return;
    }

    if (item.value?.id === id) {
      item.value = resp.data;
    }
    toast.success(t(archived ? "items.toast.item_archived" : "items.toast.item_restored"));
  }

  type FilteredAttachments = {
    attachments: ItemAttachment[];
    warranty: ItemAttachment[];
    manuals: ItemAttachment[];
    receipts: ItemAttachment[];
  };

  type Photo = {
    thumbnailSrc?: string;
    originalSrc: string;
    attachmentId: string;
    originalType?: string;
  };

  const itemTags = computed(() => {
    return useTagStore().withAncestors(item.value?.tags || []);
  });

  const photos = computed<Photo[]>(() => {
    if (!item.value) {
      return [];
    }
    return (
      item.value.attachments.reduce((acc, cur) => {
        if (cur.type === "photo" && !isVideoAttachment(cur)) {
          const photo: Photo = {
            originalSrc: api.authURL(`/entities/${item.value!.id}/attachments/${cur.id}`),
            originalType: cur.mimeType,
            attachmentId: cur.id,
          };
          if (cur.thumbnail) {
            photo.thumbnailSrc = api.authURL(`/entities/${item.value!.id}/attachments/${cur.thumbnail.id}`);
          } else {
            photo.thumbnailSrc = photo.originalSrc; // fallback to itself if no thumbnail
          }
          acc.push(photo);
        }
        return acc;
      }, [] as Photo[]) || []
    );
  });

  const attachments = computed<FilteredAttachments>(() => {
    if (!item.value) {
      return {
        attachments: [],
        manuals: [],
        warranty: [],
        receipts: [],
      };
    }

    return item.value.attachments.reduce(
      (acc, attachment) => {
        // A video filed as a photo is listed here, where it can be played.
        if (attachment.type === "photo" && !isVideoAttachment(attachment)) {
          return acc;
        }
        if (attachment.type === "warranty") {
          acc.warranty.push(attachment);
        } else if (attachment.type === "manual") {
          acc.manuals.push(attachment);
        } else if (attachment.type === "receipt") {
          acc.receipts.push(attachment);
        } else {
          acc.attachments.push(attachment);
        }
        return acc;
      },
      {
        attachments: [] as ItemAttachment[],
        warranty: [] as ItemAttachment[],
        manuals: [] as ItemAttachment[],
        receipts: [] as ItemAttachment[],
      }
    );
  });

  const assetID = computed<Details>(() => {
    if (!item.value) {
      return [];
    }

    if (item.value?.assetId === "000-000") {
      return [];
    }

    return [
      {
        name: "items.asset_id",
        text: item.value?.assetId,
      },
    ];
  });

  // The breadcrumb follows the parent chain, so when the parent is an item it
  // shows where the parent is, not necessarily where this item is (#1688).
  const hasParentItem = computed(() => !!item.value?.parent && !item.value.parent.entityType?.isLocation);
  // locationId is only set when the item has a location of its own.
  const hasOwnLocation = computed(() => hasParentItem.value && !!item.value?.locationId);

  const box = computed(() => splitManaged(item.value?.fields));

  const itemDetails = computed<Details>(() => {
    if (!item.value) {
      return [];
    }

    const ret: Details = [
      {
        name: "items.quantity",
        text: item.value?.quantity,
        slot: "quantity",
      },
      {
        name: "items.location",
        text: item.value?.location?.name || "",
        slot: "location",
      },
      {
        name: "items.serial_number",
        text: item.value?.serialNumber,
        copyable: true,
      },
      {
        name: "items.model_number",
        text: item.value?.modelNumber,
        copyable: true,
      },
      {
        name: "items.manufacturer",
        text: item.value?.manufacturer,
        copyable: true,
      },
      {
        name: "items.insured",
        text: item.value?.insured ? t("global.yes") : t("global.no"),
      },
      {
        name: "items.archived",
        text: item.value?.archived ? t("global.yes") : t("global.no"),
      },
      {
        name: "items.notes",
        type: "markdown",
        text: item.value?.notes,
      },
      ...assetID.value,
      ...(box.value.pair.code ? [{ name: "box_code.label", slot: "box-code", text: box.value.pair.code }] : []),
      ...(box.value.pair.raw ? [{ name: "box_code.raw_label", text: box.value.pair.raw, copyable: true }] : []),
      ...box.value.others.map(field => {
        /**
         * Support Special URL Syntax
         */
        const url = maybeUrl(field.textValue);
        if (url.isUrl) {
          return {
            type: "link",
            name: field.name,
            text: url.text,
            href: url.url,
          } as AnyDetail;
        }

        return {
          name: field.name,
          text: field.textValue,
        };
      }),
    ];

    if (!preferences.value.showEmpty) {
      return filterZeroValues(ret);
    }

    return ret;
  });

  const showAttachments = computed(() => {
    if (preferences.value?.showEmpty) {
      return true;
    }

    return (
      attachments.value.attachments.length > 0 ||
      attachments.value.warranty.length > 0 ||
      attachments.value.manuals.length > 0 ||
      attachments.value.receipts.length > 0
    );
  });

  const attachmentDetails = computed(() => {
    const details: Detail[] = [];

    const push = (name: string, slot: string) => {
      details.push({
        name,
        text: "",
        slot,
      });
    };

    if (attachments.value.attachments.length > 0) {
      push("items.attachments", "attachments");
    }

    if (attachments.value.warranty.length > 0) {
      push("items.warranty", "warranty");
    }

    if (attachments.value.manuals.length > 0) {
      push("items.manuals", "manuals");
    }

    if (attachments.value.receipts.length > 0) {
      push("items.receipts", "receipts");
    }

    return details;
  });

  const showWarranty = computed(() => {
    if (preferences.value.showEmpty) {
      return true;
    }
    return item.value?.lifetimeWarranty || validDate(item.value?.warrantyExpires);
  });

  const warrantyDetails = computed(() => {
    const details: Details = [
      {
        name: "items.lifetime_warranty",
        text: item.value?.lifetimeWarranty ? t("global.yes") : t("global.no"),
      },
    ];

    if (item.value?.lifetimeWarranty) {
      details.push({
        name: "items.warranty_expires",
        text: "N/A",
      });
    } else {
      details.push({
        name: "items.warranty_expires",
        text: item.value?.warrantyExpires || "",
        type: "date",
        date: true,
      });
    }

    details.push({
      name: "items.warranty_details",
      type: "markdown",
      text: item.value?.warrantyDetails || "",
    });

    if (!preferences.value.showEmpty) {
      return filterZeroValues(details);
    }

    return details;
  });

  const showPurchase = computed(() => {
    if (preferences.value.showEmpty) {
      return true;
    }
    return item.value?.purchaseFrom || item.value?.purchasePrice !== 0 || validDate(item.value?.purchaseDate);
  });

  const purchaseDetails = computed<Details>(() => {
    const v: Details = [
      {
        name: "items.purchased_from",
        text: item.value?.purchaseFrom || "",
      },
      {
        name: "items.purchase_price",
        text: String(item.value?.purchasePrice) || "",
        type: "currency",
      },
      {
        name: "items.purchase_date",
        text: item.value?.purchaseDate || "",
        type: "date",
        date: true,
      },
    ];

    if (!preferences.value.showEmpty) {
      return filterZeroValues(v);
    }

    return v;
  });

  const showEstimatedMarketValue = computed(() => {
    if (preferences.value.showEmpty) {
      return true;
    }
    return (
      item.value?.estimatedMarketValue != null ||
      validDate(item.value?.estimatedMarketValueDate) ||
      !!item.value?.estimatedMarketValueJustification
    );
  });

  const estimatedMarketValueDetails = computed<Details>(() => {
    const v: Details = [
      item.value?.estimatedMarketValue != null
        ? {
            name: "items.estimated_market_value",
            text: String(item.value.estimatedMarketValue),
            type: "currency",
          }
        : {
            name: "items.estimated_market_value",
            text: "",
          },
      {
        name: "items.estimated_market_value_date",
        text: item.value?.estimatedMarketValueDate || "",
        type: "date",
        date: true,
      },
      {
        name: "items.estimated_market_value_justification",
        type: "markdown",
        text: item.value?.estimatedMarketValueJustification || "",
      },
    ];

    if (!preferences.value.showEmpty) {
      return filterZeroValues(v);
    }

    return v;
  });

  const showSold = computed(() => {
    if (preferences.value.showEmpty) {
      return true;
    }
    return (
      item.value?.soldTo || item.value?.soldPrice !== 0 || validDate(item.value?.soldDate) || item.value?.soldNotes
    );
  });

  const soldDetails = computed<Details>(() => {
    const v: Details = [
      {
        name: "items.sold_to",
        text: item.value?.soldTo || "",
      },
      {
        name: "items.sold_price",
        text: String(item.value?.soldPrice) || "",
        type: "currency",
      },
      {
        name: "items.sold_at",
        text: item.value?.soldDate || "",
        type: "date",
        date: true,
      },
      {
        name: "items.sold_notes",
        type: "markdown",
        text: item.value?.soldNotes || "",
      },
    ];

    if (!preferences.value.showEmpty) {
      return filterZeroValues(v);
    }

    return v;
  });

  // A new object, not an edit in place: a reload still on its way sees the change
  // and does not bring the attachment back.
  function removeAttachment(attachmentId: string) {
    item.value = { ...item.value!, attachments: item.value!.attachments.filter(a => a.id !== attachmentId) };
  }

  // The viewer belongs to this page even when the edit tab opened it.
  function onVideoDeleted(attachmentId: string) {
    removeAttachment(attachmentId);
    uploader.remove(attachmentId);
  }

  function openImageDialog(img: Photo, itemId: string) {
    openDialog(DialogID.ItemImage, {
      params: {
        type: "preloaded",
        originalSrc: img.originalSrc,
        originalType: img.originalType,
        thumbnailSrc: img.thumbnailSrc,
        attachmentId: img.attachmentId,
        itemId,
      },
      onClose: result => {
        if (result?.action === "delete") {
          removeAttachment(result.id);
        }
      },
    });
  }

  const currentUrl = computed(() => {
    return window.location.href;
  });

  const currentPath = computed(() => {
    return route.path;
  });

  const tabs = computed(() => {
    return [
      {
        id: "details",
        name: "global.details",
        to: `/item/${itemId.value}`,
      },
      {
        id: "log",
        name: "global.maintenance",
        to: `/item/${itemId.value}/maintenance`,
      },
      {
        id: "edit",
        name: "global.edit",
        to: `/item/${itemId.value}/edit`,
      },
    ];
  });

  const fullpath = computedAsync(async () => {
    if (!item.value) {
      return [];
    }

    const resp = await api.items.fullpath(item.value.id);
    if (resp.error) {
      toast.error(t("items.toast.failed_load_item"));
      return [];
    }

    return resp.data;
  });

  const ownLocationPath = computedAsync(async () => {
    const locationId = hasOwnLocation.value ? item.value?.location?.id : undefined;
    if (!locationId) {
      return [];
    }

    const resp = await api.items.fullpath(locationId);
    if (resp.error) {
      return [];
    }

    return resp.data;
  });

  const {
    data: items,
    pending: itemsPending,
    refresh: refreshItemList,
  } = useAsyncData(
    () => itemId.value + "_item_list",
    async () => {
      if (!itemId.value) {
        return [];
      }

      // parentIds matches by location, which drops children stored elsewhere.
      const resp = await api.items.getAll({
        parentItemIds: [itemId.value],
      });

      if (resp.error) {
        toast.error(t("items.toast.failed_load_items"));
        return [];
      }

      return resp.data.items;
    },
    {
      watch: [itemId],
    }
  );
  onDataRefresh(
    items,
    itemsPending,
    async () => unwrap(await api.items.getAll({ parentItemIds: [itemId.value] })).items,
    () => itemId.value
  );

  async function duplicateItem(settings?: DuplicateSettings) {
    if (!item.value) {
      return;
    }

    const duplicateSettings = settings
      ? {
          copyMaintenance: settings.copyMaintenance,
          copyAttachments: settings.copyAttachments,
          copyCustomFields: settings.copyCustomFields,
          copyPrefix: settings.copyPrefixOverride ?? t("items.duplicate.prefix"),
        }
      : {
          copyMaintenance: preferences.value.duplicateSettings.copyMaintenance,
          copyAttachments: preferences.value.duplicateSettings.copyAttachments,
          copyCustomFields: preferences.value.duplicateSettings.copyCustomFields,
          copyPrefix: preferences.value.duplicateSettings.copyPrefixOverride ?? t("items.duplicate.prefix"),
        };

    const { error, data } = await api.items.duplicate(itemId.value, duplicateSettings);

    if (error) {
      toast.error(t("items.toast.failed_duplicate_item"));
      return;
    }

    navigateTo(`/item/${data.id}`);
  }

  function handleDuplicateClick(event: MouseEvent) {
    if (event.shiftKey) {
      openDialog(DialogID.DuplicateTemporarySettings);
    } else {
      duplicateItem();
    }
  }

  const confirm = useConfirm();

  async function deleteItem() {
    const confirmed = await confirm.open(t("items.delete_item_confirm"));

    if (!confirmed.data) {
      return;
    }

    const { error } = await api.items.delete(itemId.value);
    if (error) {
      toast.error(t("items.toast.failed_delete_item"));
      return;
    }
    toast.success(t("items.toast.item_deleted"));
    navigateTo("/home");
  }

  async function saveAsTemplate() {
    if (!item.value) {
      return;
    }

    const NIL_UUID = "00000000-0000-0000-0000-000000000000";

    // Create template from item data
    const templateData = {
      name: `Template: ${item.value.name}`,
      description: "",
      notes: "",
      defaultName: item.value.name,
      defaultDescription: item.value.description || "",
      defaultQuantity: item.value.quantity,
      defaultInsured: item.value.insured,
      defaultManufacturer: item.value.manufacturer || "",
      defaultModelNumber: item.value.modelNumber || "",
      defaultLifetimeWarranty: item.value.lifetimeWarranty,
      defaultWarrantyDetails: item.value.warrantyDetails || "",
      defaultLocationId: item.value.location?.id || item.value.parent?.id || "",
      defaultTagIds: item.value.tags?.map(l => l.id) || [],
      includeWarrantyFields: !!(
        item.value.warrantyDetails ||
        item.value.lifetimeWarranty ||
        item.value.warrantyExpires
      ),
      includePurchaseFields: !!(item.value.purchaseFrom || item.value.purchasePrice || item.value.purchaseDate),
      includeSoldFields: !!(item.value.soldTo || item.value.soldPrice || item.value.soldDate),
      // A template must not put every later entry into this one's box.
      fields: item.value.fields
        .filter(field => !isManagedName(field.name))
        .map(field => ({
          id: NIL_UUID,
          name: field.name,
          type: "text",
          textValue: field.textValue || "",
        })),
    };

    const { data, error } = await api.templates.create(templateData);
    if (error) {
      toast.error(t("components.template.toast.create_failed"));
      return;
    }

    toast.success(t("components.template.toast.saved_as_template", { name: templateData.name }));
    navigateTo(`/template/${data.id}`);
  }

  async function createSubitem() {
    openDialog(DialogID.CreateEntity, {
      params: {
        baseType: "item",
        subItem: true,
      },
    });
  }
</script>

<template>
  <BaseContainer v-if="item">
    <!-- set page title -->
    <Title>{{ item.name }}</Title>

    <ItemImageDialog />
    <ItemPdfDialog />
    <ItemVideoDialog @deleted="onVideoDeleted" />
    <ItemVideoUploadDialog />
    <Dialog :dialog-id="DialogID.DuplicateTemporarySettings">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{ $t("items.duplicate.temporary_title") }}</DialogTitle>
        </DialogHeader>
        <ItemDuplicateSettings v-model="temporaryDuplicateSettings" />
        <DialogFooter>
          <Button
            @click="
              closeDialog(DialogID.DuplicateTemporarySettings);
              duplicateItem(temporaryDuplicateSettings);
            "
          >
            {{ $t("global.duplicate") }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <section>
      <div
        v-if="item.archived"
        role="status"
        class="mb-3 flex flex-wrap items-center gap-2 rounded-lg border border-destructive/50 bg-destructive/10 p-3 text-foreground"
      >
        <MdiArchive class="size-5 shrink-0 text-destructive" aria-hidden="true" />
        <span class="grow text-sm font-medium">{{ $t("items.archived_banner") }}</span>
        <Button
          v-if="canArchive"
          v-write-guard
          variant="outline"
          class="min-h-11"
          :disabled="archiving"
          @click="setArchived(false)"
        >
          <MdiArchiveArrowUp class="mr-2 size-4" />
          {{ $t("items.restore_from_archive") }}
        </Button>
      </div>
      <Card class="p-3">
        <header :class="{ 'mb-2': item.description }">
          <div class="flex flex-wrap items-end gap-2">
            <div
              class="mb-auto flex size-12 items-center justify-center rounded-full bg-secondary text-secondary-foreground"
            >
              <MdiPackageVariant class="size-7" />
            </div>
            <div>
              <Breadcrumb v-if="fullpath && fullpath.length > 0">
                <BreadcrumbList>
                  <BreadcrumbItem v-for="(part, idx) in fullpath" :key="part.id">
                    <BreadcrumbLink
                      v-if="idx < fullpath.length - 1"
                      as-child
                      class="text-foreground/70 hover:underline"
                    >
                      <NuxtLink :to="`/${part.type}/${part.id}`">
                        {{ part.name }}
                      </NuxtLink>
                    </BreadcrumbLink>
                    <template v-else>
                      {{ part.name }}
                    </template>
                    <BreadcrumbSeparator v-if="idx < fullpath.length - 1" :key="`sep-${part.id}`" />
                  </BreadcrumbItem>
                </BreadcrumbList>
              </Breadcrumb>
              <div
                v-if="ownLocationPath && ownLocationPath.length > 0"
                class="flex flex-wrap items-center gap-1 text-sm text-foreground/70"
              >
                <MdiMapMarkerOutline class="size-4 shrink-0" />
                <Breadcrumb :aria-label="$t('items.location')">
                  <BreadcrumbList>
                    <BreadcrumbItem v-for="(part, idx) in ownLocationPath" :key="part.id">
                      <BreadcrumbLink as-child class="text-foreground/70 hover:underline">
                        <NuxtLink :to="`/${part.type}/${part.id}`">
                          {{ part.name }}
                        </NuxtLink>
                      </BreadcrumbLink>
                      <BreadcrumbSeparator v-if="idx < ownLocationPath.length - 1" :key="`sep-${part.id}`" />
                    </BreadcrumbItem>
                  </BreadcrumbList>
                </Breadcrumb>
                <span>({{ $t("items.own_location") }})</span>
              </div>
              <h1 class="text-wrap pb-1 text-2xl">
                {{ item ? item.name : "" }}
              </h1>
              <div class="flex flex-wrap gap-2 pb-1">
                <TagChip v-for="tag in itemTags" :key="tag.id" :tag="tag" size="sm" :ancestors="tag.ancestors" />
              </div>
              <div class="flex flex-wrap gap-1 text-wrap text-xs">
                <div>
                  {{ $t("items.created_at") }}
                  <DateTime :date="item?.createdAt" />
                </div>
                -
                <div>
                  {{ $t("items.updated_at") }}
                  <DateTime :date="item?.updatedAt" />
                </div>
              </div>
            </div>
            <div class="ml-auto mt-2 flex flex-wrap items-center justify-between gap-2">
              <LabelTemplatePrintButton :id="item.id" type="item" :name="item.name" />
              <Button as-child variant="outline" class="w-9 md:w-auto">
                <NuxtLink :to="{ path: '/box-finder', query: { item: item.id } }" :aria-label="$t('box_finder.action')">
                  <MdiCrosshairsGps />
                  <span class="hidden md:inline">{{ $t("box_finder.action") }}</span>
                </NuxtLink>
              </Button>
              <PageQRCode :name="item.name" :asset-id="item.assetId" />
              <Button
                v-write-guard
                class="w-9 md:w-auto"
                :aria-label="$t('global.create_subitem')"
                @click="createSubitem"
              >
                <MdiPlus />
                <span class="hidden md:inline">{{ $t("global.create_subitem") }}</span>
              </Button>

              <!-- More actions dropdown -->
              <DropdownMenu>
                <DropdownMenuTrigger as-child>
                  <Button variant="outline" size="icon" :aria-label="$t('global.more_actions')">
                    <MdiDotsVertical class="size-5" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" class="w-48">
                  <DropdownMenuItem v-write-guard @click="handleDuplicateClick">
                    <MdiPlusBoxMultipleOutline class="mr-2 size-4" />
                    {{ $t("global.duplicate") }}
                  </DropdownMenuItem>
                  <DropdownMenuItem v-write-guard @click="saveAsTemplate">
                    <MdiContentSaveEdit class="mr-2 size-4" />
                    {{ $t("components.template.save_as_template") }}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    v-if="canArchive"
                    v-write-guard
                    :disabled="archiving"
                    @click="setArchived(!item.archived)"
                  >
                    <component :is="item.archived ? MdiArchiveArrowUp : MdiArchive" class="mr-2 size-4" />
                    {{ item.archived ? $t("items.restore_from_archive") : $t("items.archive") }}
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem v-write-guard class="text-destructive focus:text-destructive" @click="deleteItem">
                    <MdiDelete class="mr-2 size-4" />
                    {{ $t("global.delete") }}
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          </div>
        </header>
        <Separator v-if="item.description" />
        <div v-if="item.description" class="prose max-w-full p-1">
          <Markdown class="text-base" :source="item.description" />
        </div>
      </Card>

      <div class="mb-6 mt-3 flex flex-wrap items-center justify-between">
        <ButtonGroup>
          <Button
            v-for="tab in tabs"
            :key="tab.id"
            as-child
            :variant="tab.to === currentPath ? 'default' : 'outline'"
            size="sm"
          >
            <NuxtLink v-write-guard="tab.id === 'edit'" :to="tab.to">
              {{ $t(tab.name) }}
            </NuxtLink>
          </Button>
        </ButtonGroup>
      </div>
    </section>

    <section>
      <div class="space-y-6">
        <!-- this renders the other pages content -->
        <NuxtPage :item="item" :page-key="itemId" />

        <!-- anything in this is not rendered if on another page -->
        <BaseCard v-if="!hasNested" collapsable>
          <template #title> {{ $t("items.details") }} </template>
          <template #title-actions>
            <div class="mt-2 flex flex-wrap items-center justify-between gap-4">
              <Label class="flex cursor-pointer items-center gap-2">
                <Switch v-model="preferences.showEmpty" />
                {{ $t("items.show_empty") }}
              </Label>
              <div class="space-x-1">
                <CopyText :text="currentUrl" :icon-size="16" />
              </div>
            </div>
          </template>
          <DetailsSection :details="itemDetails">
            <template #box-code="{ detail }">
              <NuxtLink
                :to="{ path: '/box', query: { code: box.pair.code } }"
                class="inline-flex min-h-6 flex-wrap items-center gap-x-2 break-all text-primary underline"
              >
                {{ detail.text }}
                <span class="text-xs">{{ $t("box_code.view_box") }}</span>
              </NuxtLink>
            </template>
            <template #location="{ detail }">
              <NuxtLink v-if="item.location" :to="`/location/${item.location.id}`" class="hover:underline">
                {{ detail.text }}
              </NuxtLink>
              <span v-if="item.location && hasParentItem" class="ml-1 text-foreground/70">
                ({{ hasOwnLocation ? $t("items.own_location") : $t("items.location_from_parent") }})
              </span>
            </template>
            <template #quantity="{ detail }">
              <div class="flex items-center">
                {{ detail.text }}
                <!-- only dimmed where there is a pointer that can hover to reveal them -->
                <span
                  class="my-0 ml-4 inline-flex gap-2 transition-opacity duration-75 [@media(hover:hover)]:opacity-10 [@media(hover:hover)]:focus-within:opacity-100 [@media(hover:hover)]:group-hover:opacity-100"
                >
                  <Button
                    v-write-guard
                    size="icon"
                    variant="outline"
                    class="size-11 rounded-full [@media(hover:hover)]:size-8"
                    :aria-label="$t('items.decrease_quantity')"
                    @click="adjustQuantity(-1)"
                  >
                    <MdiMinus class="size-4 [@media(hover:hover)]:size-3" />
                  </Button>
                  <Button
                    v-write-guard
                    size="icon"
                    variant="outline"
                    class="size-11 rounded-full [@media(hover:hover)]:size-8"
                    :aria-label="$t('items.increase_quantity')"
                    @click="adjustQuantity(1)"
                  >
                    <MdiPlus class="size-4 [@media(hover:hover)]:size-3" />
                  </Button>
                </span>
              </div>
            </template>
          </DetailsSection>
        </BaseCard>

        <!-- anything in this is not rendered if on another page -->
        <template v-if="!hasNested">
          <BaseCard collapsable>
            <template #title> {{ $t("components.item.upload_controls.title") }} </template>
            <div class="border-t p-4">
              <ItemAttachmentUploadControls />
            </div>
          </BaseCard>

          <BaseCard v-if="photos && photos.length > 0">
            <template #title> {{ $t("items.photos") }} </template>
            <div class="scroll-bg container mx-auto flex max-h-[500px] flex-wrap gap-2 overflow-y-scroll border-t p-4">
              <button v-for="(img, i) in photos" :key="i" @click="openImageDialog(img, item.id)">
                <img class="max-h-[200px] rounded" :src="img.thumbnailSrc" :alt="$t('items.photo')" loading="lazy" />
              </button>
            </div>
          </BaseCard>

          <BaseCard v-if="showAttachments" collapsable>
            <template #title> {{ $t("items.attachments") }} </template>
            <DetailsSection v-if="attachmentDetails.length > 0" :details="attachmentDetails">
              <template #manuals>
                <ItemAttachmentsList
                  v-if="attachments.manuals.length > 0"
                  :attachments="attachments.manuals"
                  :item-id="item.id"
                  @deleted="removeAttachment"
                />
              </template>
              <template #attachments>
                <ItemAttachmentsList
                  v-if="attachments.attachments.length > 0"
                  :attachments="attachments.attachments"
                  :item-id="item.id"
                  @deleted="removeAttachment"
                />
              </template>
              <template #warranty>
                <ItemAttachmentsList
                  v-if="attachments.warranty.length > 0"
                  :attachments="attachments.warranty"
                  :item-id="item.id"
                  @deleted="removeAttachment"
                />
              </template>
              <template #receipts>
                <ItemAttachmentsList
                  v-if="attachments.receipts.length > 0"
                  :attachments="attachments.receipts"
                  :item-id="item.id"
                  @deleted="removeAttachment"
                />
              </template>
            </DetailsSection>
            <div v-else>
              <p class="px-6 pb-4 text-foreground/70">{{ $t("items.no_attachments") }}</p>
            </div>
          </BaseCard>

          <BaseCard v-if="showPurchase" collapsable>
            <template #title> {{ $t("items.purchase_details") }} </template>
            <DetailsSection :details="purchaseDetails" />
          </BaseCard>

          <BaseCard v-if="showEstimatedMarketValue" collapsable>
            <template #title> {{ $t("items.estimated_market_value_details") }} </template>
            <DetailsSection :details="estimatedMarketValueDetails" />
          </BaseCard>

          <BaseCard v-if="showWarranty" collapsable>
            <template #title> {{ $t("items.warranty_details") }} </template>
            <DetailsSection :details="warrantyDetails" />
          </BaseCard>

          <BaseCard v-if="showSold" collapsable>
            <template #title> {{ $t("items.sold_details") }} </template>
            <DetailsSection :details="soldDetails" />
          </BaseCard>
        </template>
      </div>
    </section>

    <section v-if="items && items.length > 0" class="mt-6">
      <ItemViewSelectable :items="items" @refresh="refreshItemList" />
    </section>
  </BaseContainer>
</template>

<style lang="css" scoped>
  /* Style dialog background */
  dialog::backdrop {
    background: rgba(0, 0, 0, 0.5);
  }
</style>
