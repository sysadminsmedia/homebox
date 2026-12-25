<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
  import { Button, buttonVariants } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { useConfirm } from "@/composables/use-confirm";
  import { toast } from "@/components/ui/sonner";
  import MdiClose from "~icons/mdi/close";
  import MdiDownload from "~icons/mdi/download";
  import MdiDelete from "~icons/mdi/delete";

  const { t } = useI18n();
  const confirm = useConfirm();

  const { activeDialog, closeDialog, registerOpenDialogCallback } = useDialog();

  const api = useUserApi();

  // Reported to the page the viewer is mounted in, which outlives whatever opened it.
  const emit = defineEmits<{ deleted: [attachmentId: string] }>();

  const video = reactive({ attachmentId: "", itemId: "", title: "", src: "", failed: false });

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.ItemVideo, params => {
      video.attachmentId = params.attachmentId;
      video.itemId = params.itemId;
      video.title = params.title;
      video.src = api.authURL(`/entities/${params.itemId}/attachments/${params.attachmentId}`);
      video.failed = false;
    });

    onUnmounted(() => {
      cleanup();
      // Otherwise it stays the active dialog and reopens, empty, on the next page.
      closeDialog(DialogID.ItemVideo);
    });
  });

  async function deleteAttachment() {
    // Captured now: the viewer can be closed and reopened on another video
    // while the confirmation or the request is pending.
    const { itemId, attachmentId } = video;

    const confirmed = await confirm.open(t("items.delete_attachment_confirm"));

    if (confirmed.isCanceled) {
      return;
    }

    // fetch rejects when the connection drops.
    const response = await api.items.attachments.delete(itemId, attachmentId).catch(() => null);

    // Only the server's own answer counts: a proxy's sign-in page says 200.
    if (response?.status !== 204) {
      toast.error(t("items.toast.failed_delete_attachment"));
      return;
    }

    emit("deleted", attachmentId);
    if (activeDialog.value === DialogID.ItemVideo && video.attachmentId === attachmentId) {
      closeDialog(DialogID.ItemVideo);
    }
    toast.success(t("items.toast.attachment_deleted"));
  }
</script>

<template>
  <Dialog :dialog-id="DialogID.ItemVideo">
    <DialogContent class="flex max-h-[90svh] w-[calc(100vw_-_1rem)] max-w-3xl flex-col gap-2 p-2 sm:p-4" disable-close>
      <div class="flex items-center gap-2">
        <DialogTitle class="min-w-0 flex-1 truncate">{{ video.title }}</DialogTitle>
        <DialogDescription class="sr-only">{{ $t("components.item.video_dialog.description") }}</DialogDescription>
        <Button
          v-write-guard
          variant="destructive"
          size="icon"
          :aria-label="$t('global.delete')"
          @click="deleteAttachment"
        >
          <MdiDelete aria-hidden="true" />
        </Button>
        <a
          :class="buttonVariants({ size: 'icon' })"
          :href="video.src"
          :download="video.title"
          :aria-label="$t('global.download')"
        >
          <MdiDownload aria-hidden="true" />
        </a>
        <Button size="icon" :aria-label="$t('global.close')" @click="closeDialog(DialogID.ItemVideo)">
          <MdiClose aria-hidden="true" />
        </Button>
      </div>
      <p v-if="video.failed" role="alert" class="text-sm">{{ $t("components.item.video_dialog.cannot_play") }}</p>
      <!-- eslint-disable-next-line vuejs-accessibility/media-has-caption -->
      <video
        :key="video.src"
        :src="video.src"
        class="min-h-0 w-full rounded bg-black"
        controls
        playsinline
        preload="metadata"
        @error="video.failed = true"
      />
    </DialogContent>
  </Dialog>
</template>
