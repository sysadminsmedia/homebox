<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
  import { Button, buttonVariants } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { useConfirm } from "@/composables/use-confirm";
  import { toast } from "@/components/ui/sonner";
  import PdfViewer from "~/components/Item/PdfViewer.vue";
  import MdiClose from "~icons/mdi/close";
  import MdiDownload from "~icons/mdi/download";
  import MdiDelete from "~icons/mdi/delete";

  const { t } = useI18n();
  const confirm = useConfirm();

  const { closeDialog, registerOpenDialogCallback } = useDialog();

  const api = useUserApi();

  const pdf = reactive({ attachmentId: "", itemId: "", title: "", src: "" });

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.ItemPdf, params => {
      pdf.attachmentId = params.attachmentId;
      pdf.itemId = params.itemId;
      pdf.title = params.title;
      pdf.src = api.authURL(`/entities/${params.itemId}/attachments/${params.attachmentId}`);
    });

    onUnmounted(cleanup);
  });

  async function deleteAttachment() {
    const confirmed = await confirm.open(t("items.delete_attachment_confirm"));

    if (confirmed.isCanceled) {
      return;
    }

    const { error } = await api.items.attachments.delete(pdf.itemId, pdf.attachmentId);

    if (error) {
      toast.error(t("items.toast.failed_delete_attachment"));
      return;
    }

    closeDialog(DialogID.ItemPdf, {
      action: "delete",
      id: pdf.attachmentId,
    });
    toast.success(t("items.toast.attachment_deleted"));
  }
</script>

<template>
  <Dialog :dialog-id="DialogID.ItemPdf">
    <DialogContent class="flex h-[90svh] w-[calc(100vw_-_1rem)] max-w-4xl flex-col gap-2 p-2 sm:p-4" disable-close>
      <div class="flex items-center gap-2">
        <DialogTitle class="min-w-0 flex-1 truncate">{{ pdf.title }}</DialogTitle>
        <DialogDescription class="sr-only">{{ $t("components.item.pdf_viewer.description") }}</DialogDescription>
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
          :href="pdf.src"
          :download="pdf.title"
          :aria-label="$t('global.download')"
        >
          <MdiDownload aria-hidden="true" />
        </a>
        <Button size="icon" :aria-label="$t('global.close')" @click="closeDialog(DialogID.ItemPdf)">
          <MdiClose aria-hidden="true" />
        </Button>
      </div>
      <PdfViewer :key="pdf.src" :src="pdf.src" />
    </DialogContent>
  </Dialog>
</template>
