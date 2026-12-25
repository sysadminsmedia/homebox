<script setup lang="ts">
  import { ref, reactive, computed } from 'vue';
  import {
    provideDialogContext,
    DialogID,
    type DialogParamsMap,
  } from './utils';
  import { toast } from '@/components/ui/sonner';
  import { useConnectivity } from '~~/composables/use-connectivity';

  const activeDialog = ref<DialogID | null>(null);
  const activeAlerts = reactive<string[]>([]);
  const openDialogCallbacks = new Map<DialogID, (params: any) => void>();

  // onClose for the currently-open dialog (only one dialog can be active)
  let activeOnCloseCallback: ((result?: any) => void) | undefined;

  const registerOpenDialogCallback = <T extends DialogID>(
    dialogId: T,
    callback: (params?: T extends keyof DialogParamsMap ? DialogParamsMap[T] : undefined) => void
  ) => {
    openDialogCallbacks.set(dialogId, callback as (params: any) => void);
    return () => {
      openDialogCallbacks.delete(dialogId);
    };
  };

  const { readOnly } = useConnectivity();
  const { $i18nGlobal } = useNuxtApp();

  // Dialogs whose only purpose is to change something. Refusing them here covers
  // every way in: menus, the quick menu and keyboard shortcuts.
  const writeDialogs = new Set<DialogID>([
    DialogID.AttachmentEdit,
    DialogID.ChangePassword,
    DialogID.CreateApiKey,
    DialogID.CreateEntity,
    DialogID.CreateEntityType,
    DialogID.CreateFederatedCredential,
    DialogID.CreateLabelTemplate,
    DialogID.CreateTag,
    DialogID.CreateCollection,
    DialogID.CreateGroupInvite,
    DialogID.JoinCollection,
    DialogID.OIDCConfirm,
    DialogID.CreateNotifier,
    DialogID.CreateTemplate,
    DialogID.EditMaintenance,
    DialogID.Import,
    DialogID.ProductImport,
    DialogID.UpdateTag,
    DialogID.UpdateLabelTemplate,
    DialogID.UpdateLocation,
    DialogID.UpdateTemplate,
    DialogID.ItemChangeDetails,
    DialogID.ItemVideoUpload,
    DialogID.UpdateEntityType,
    DialogID.WipeInventory,
  ]);

  const openDialog = <T extends DialogID>(dialogId: T, options?: any) => {
    if (activeAlerts.length > 0) return;
    if (readOnly.value && writeDialogs.has(dialogId)) {
      toast.error(($i18nGlobal as { t: (key: string) => string }).t('offline.write_blocked'), {
        id: 'offline-read-only',
      });
      return;
    }

    activeDialog.value = dialogId;
    activeOnCloseCallback = options?.onClose;

    const openCallback = openDialogCallbacks.get(dialogId);
    if (openCallback) {
      openCallback(options?.params);
    }
  };

  function closeDialog(dialogId?: DialogID, result?: any) {
    // No dialogId passed -> close current active dialog without result
    if (!dialogId) {
      if (activeDialog.value) {
        // call onClose (if any) with no result
        activeOnCloseCallback?.(undefined);
        activeOnCloseCallback = undefined;
      }
      activeDialog.value = null;
      return;
    }

    // dialogId passed -> if it's the active dialog, call onClose with result
    if (activeDialog.value && activeDialog.value === dialogId) {
      activeOnCloseCallback?.(result);
      activeOnCloseCallback = undefined;
      activeDialog.value = null;
    }
  }

  const addAlert = (alertId: string) => {
    activeAlerts.push(alertId);
  };

  const removeAlert = (alertId: string) => {
    const index = activeAlerts.indexOf(alertId);
    if (index !== -1) activeAlerts.splice(index, 1);
  };

  // Provide context to child components
  provideDialogContext({
    activeDialog: computed(() => activeDialog.value),
    registerOpenDialogCallback,
    openDialog,
    closeDialog,
    activeAlerts: computed(() => activeAlerts),
    addAlert,
    removeAlert,
  });
</script>

<template>
  <slot />
</template>
