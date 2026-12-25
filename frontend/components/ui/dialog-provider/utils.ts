import { computed, type ComputedRef } from "vue";
import { createContext } from "reka-ui";
import { useMagicKeys, useActiveElement } from "@vueuse/core";
import type {
  BarcodeProduct,
  GroupInvitation,
  EntitySummary,
  MaintenanceEntry,
  MaintenanceEntryWithDetails,
} from "~~/lib/api/types/data-contracts";
import type { ProductBarcode } from "~~/lib/product-barcode";
import type { DiffCurrent, DiffRow } from "~~/lib/product-merge";
import type { AttachmentTypes } from "~~/lib/api/types/non-generated";

export enum DialogID {
  AttachmentEdit = "attachment-edit",
  ChangePassword = "changePassword",
  CreateApiKey = "create-api-key",
  CreateApiKeyResult = "create-api-key-result",
  CreateEntity = "create-entity",
  CreateFederatedCredential = "create-federated-credential",
  CreateLabelTemplate = "create-label-template",
  CreatePasskey = "create-passkey",
  CreateTag = "create-tag",
  CreateCollection = "create-collection",
  CreateGroupInvite = "create-group-invite",
  JoinCollection = "join-collection",
  OIDCConfirm = "oidc-confirm",
  CreateNotifier = "create-notifier",
  CreateTemplate = "create-template",
  DuplicateSettings = "duplicate-settings",
  DuplicateTemporarySettings = "duplicate-temporary-settings",
  EditMaintenance = "edit-maintenance",
  Import = "import",
  ItemImage = "item-image",
  ItemPdf = "item-pdf",
  ItemVideo = "item-video",
  ItemVideoUpload = "item-video-upload",
  ItemTableSettings = "item-table-settings",
  PrintLabelTemplate = "print-label-template",
  ProductFind = "product-find",
  ProductImport = "product-import",
  QuickMenu = "quick-menu",
  Scanner = "scanner",
  PageQRCode = "page-qr-code",
  UpdateTag = "update-tag",
  UpdateLabelTemplate = "update-label-template",
  UpdateLocation = "update-location",
  UpdateTemplate = "update-template",
  ItemChangeDetails = "item-table-updater",
  CreateEntityType = "create-entity-type",
  UpdateEntityType = "update-entity-type",
  WipeInventory = "wipe-inventory",
}

export type ProductEditRequest = {
  current: DiffCurrent;
  onApply: (result: {
    rows: DiffRow[];
    barcode: ProductBarcode;
    image?: string;
  }) => void;
};

/**
 * - Keys present without ? => params required
 * - Keys present with ?    => params optional
 * - Keys not present       => no params allowed
 */
export type DialogParamsMap = {
  [DialogID.ItemImage]: (
    | {
        type: "preloaded";
        originalSrc: string;
        originalType?: string;
        thumbnailSrc?: string;
      }
    | {
        type: "attachment";
        mimeType: string;
        thumbnailId?: string;
      }
  ) & {
    itemId: string;
    attachmentId: string;
  };
  [DialogID.ItemPdf]: { itemId: string; attachmentId: string; title: string };
  [DialogID.ItemVideo]: { itemId: string; attachmentId: string; title: string };
  [DialogID.ItemVideoUpload]: { category: AttachmentTypes; form?: symbol };
  [DialogID.CreateEntity]:
    | {
        baseType: "item";
        product?: BarcodeProduct;
        subItem?: true;
        barcode?: ProductBarcode;
        /** The user ticked "attach product image" for `product`. */
        attachImage?: boolean;
        /** The lookup started from the create form, whose contents must be kept. */
        draft?: boolean;
      }
    | { baseType: "location" };
  [DialogID.ProductImport]?: {
    barcode?: ProductBarcode;
    /** Text to prefill when there is no validated barcode. */
    input?: string;
    draft?: boolean;
    /** Compare with an existing item instead of creating one. */
    edit?: ProductEditRequest;
  };
  [DialogID.ProductFind]?: { barcode?: ProductBarcode };
  [DialogID.Scanner]?: {
    /** "inventory" searches for the scanned product; "select" only hands it back. */
    purpose?: "inventory" | "select";
    draft?: boolean;
    onSelect?: (barcode: ProductBarcode) => void;
  };
  [DialogID.EditMaintenance]:
    | { type: "create"; itemId: string | string[] }
    | {
        type: "update";
        maintenanceEntry: MaintenanceEntry | MaintenanceEntryWithDetails;
      }
    | {
        type: "duplicate";
        maintenanceEntry: MaintenanceEntry | MaintenanceEntryWithDetails;
        itemId: string;
      };
  [DialogID.ItemChangeDetails]: {
    items: EntitySummary[];
    changeLocation?: boolean;
    addTags?: boolean;
    removeTags?: boolean;
    /** Called once the changes are saved, even if the dialog was dismissed meanwhile. */
    onDone?: () => void;
    changeBoxCode?: boolean;
  };
  [DialogID.CreateCollection]?: { redirectTo?: string };
  [DialogID.JoinCollection]?: { redirectTo?: string; inviteCode?: string };
  [DialogID.PrintLabelTemplate]: {
    itemIds?: string[];
    locationIds?: string[];
  };
  [DialogID.UpdateLabelTemplate]: {
    templateId: string;
  };
};

/**
 * Defines the payload type for a dialog's onClose callback.
 */
export type DialogResultMap = {
  [DialogID.ItemImage]?: { action: "delete"; id: string };
  [DialogID.ItemPdf]?: { action: "delete"; id: string };
  [DialogID.EditMaintenance]?: boolean;
  [DialogID.ItemChangeDetails]?: boolean;
  [DialogID.WipeInventory]?: {
    wipeTags: boolean;
    wipeLocations: boolean;
    wipeMaintenance: boolean;
  };
  [DialogID.CreateGroupInvite]?: GroupInvitation;
};

/** Helpers to split IDs by requirement */
type OptionalKeys<T> = {
  // eslint-disable-next-line @typescript-eslint/no-empty-object-type
  [K in keyof T]-?: {} extends Pick<T, K> ? K : never;
}[keyof T];

type RequiredKeys<T> = Exclude<keyof T, OptionalKeys<T>>;

type SpecifiedDialogIDs = keyof DialogParamsMap;
export type NoParamDialogIDs = Exclude<DialogID, SpecifiedDialogIDs>;
export type RequiredDialogIDs = RequiredKeys<DialogParamsMap>;
export type OptionalDialogIDs = OptionalKeys<DialogParamsMap>;

type ParamsOf<T extends DialogID> = T extends SpecifiedDialogIDs
  ? DialogParamsMap[T]
  : never;

type ResultOf<T extends DialogID> = T extends keyof DialogResultMap
  ? DialogResultMap[T]
  : void;

type OpenDialog = {
  // Dialogs with no parameters
  <T extends NoParamDialogIDs>(
    dialogId: T,
    options?: { onClose?: (result?: ResultOf<T>) => void; params?: never },
  ): void;
  // Dialogs with required parameters
  <T extends RequiredDialogIDs>(
    dialogId: T,
    options: { params: ParamsOf<T>; onClose?: (result?: ResultOf<T>) => void },
  ): void;
  // Dialogs with optional parameters
  <T extends OptionalDialogIDs>(
    dialogId: T,
    options?: {
      params?: ParamsOf<T>;
      onClose?: (result?: ResultOf<T>) => void;
    },
  ): void;
};

type CloseDialog = {
  // Close the currently active dialog, no ID specified. No result payload.
  (): void;
  // Close a specific dialog that has a defined result type.
  <T extends keyof DialogResultMap>(dialogId: T, result?: ResultOf<T>): void;
  // Close a specific dialog that has NO defined result type.
  <T extends Exclude<DialogID, keyof DialogResultMap>>(
    dialogId: T,
    result?: never,
  ): void;
  <T extends DialogID>(dialogId: T): void;
};

type OpenCallback = {
  <T extends NoParamDialogIDs>(dialogId: T, cb: () => void): () => void;
  <T extends RequiredDialogIDs>(
    dialogId: T,
    cb: (params: ParamsOf<T>) => void,
  ): () => void;
  <T extends OptionalDialogIDs>(
    dialogId: T,
    cb: (params?: ParamsOf<T>) => void,
  ): () => void;
};

export const [useDialog, provideDialogContext] = createContext<{
  activeDialog: ComputedRef<DialogID | null>;
  activeAlerts: ComputedRef<string[]>;
  registerOpenDialogCallback: OpenCallback;
  openDialog: OpenDialog;
  closeDialog: CloseDialog;
  addAlert: (alertId: string) => void;
  removeAlert: (alertId: string) => void;
}>("DialogProvider");

/**
 * Hotkey helper:
 * - No/optional params: pass dialogId + key
 * - Required params: pass dialogId + key + getParams()
 */
type HotkeyKey = {
  shift?: boolean;
  ctrl?: boolean;
  code: string;
};

export function useDialogHotkey<T extends NoParamDialogIDs | OptionalDialogIDs>(
  dialogId: T,
  key: HotkeyKey,
): void;
export function useDialogHotkey<T extends RequiredDialogIDs>(
  dialogId: T,
  key: HotkeyKey,
  getParams: () => ParamsOf<T>,
): void;
export function useDialogHotkey(
  dialogId: DialogID,
  key: HotkeyKey,
  getParams?: () => unknown,
) {
  const { openDialog } = useDialog();

  const activeElement = useActiveElement();

  const notUsingInput = computed(
    () =>
      activeElement.value?.tagName !== "INPUT" &&
      activeElement.value?.tagName !== "TEXTAREA",
  );

  useMagicKeys({
    passive: false,
    onEventFired: (event) => {
      if (
        notUsingInput.value &&
        event.type === "keydown" &&
        event.code === key.code &&
        (key.shift === undefined || event.shiftKey === key.shift) &&
        (key.ctrl === undefined || event.ctrlKey === key.ctrl)
      ) {
        if (getParams) {
          openDialog(dialogId as RequiredDialogIDs, {
            params: getParams() as never,
          });
        } else {
          openDialog(dialogId as NoParamDialogIDs);
        }
        event.preventDefault();
      }
    },
  });
}
