<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { route } from "~/lib/api/base";
  import MdiQrcode from "~icons/mdi/qrcode";
  import MdiDownload from "~icons/mdi/download";
  import MdiShareVariant from "~icons/mdi/share-variant";
  import { Button } from "@/components/ui/button";
  import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { toast } from "@/components/ui/sonner";
  import { assetUrl, qrFileName, renderQrLabel } from "~/lib/qr-label";
  import { downloadBlob, shareFile } from "~/lib/share";

  const props = defineProps<{
    /** printed on the label and used for the file name */
    name?: string;
    assetId?: string;
  }>();

  const { t } = useI18n();
  const { activeDialog, openDialog } = useDialog();
  const open = computed(() => activeDialog.value === DialogID.PageQRCode);

  const hasAssetId = computed(() => !!props.assetId && props.assetId !== "000-000");
  const source = ref<"page" | "asset">("page");
  const pageUrl = ref("");
  const target = computed(() =>
    source.value === "asset" && hasAssetId.value
      ? assetUrl(window.location.origin, useAppBase(), props.assetId!)
      : pageUrl.value
  );

  function getQRCodeUrl(data: string): string {
    return route(`/qrcode`, { data: encodeURIComponent(data) });
  }

  // The PNG is made before the click: the share sheet only opens for a fresh tap.
  const file = ref<File | null>(null);
  const sharing = ref(false);
  let renderToken = 0;

  async function render() {
    const token = ++renderToken;
    file.value = null;
    if (!open.value || !target.value) return;
    const name = props.name || document.title;
    const caption = source.value === "asset" ? props.assetId! : target.value;
    try {
      const blob = await renderQrLabel(getQRCodeUrl(target.value), [name, caption]);
      if (token === renderToken) file.value = new File([blob], qrFileName(name), { type: "image/png" });
    } catch (e) {
      console.warn("failed to render the QR label", e);
      if (token === renderToken) toast.error(t("components.global.page_qr_code.failed"));
    }
  }

  watch(open, isOpen => {
    if (isOpen) {
      pageUrl.value = window.location.href;
      source.value = "page";
    }
  });
  watch([open, target, () => props.name], render);

  function download() {
    if (file.value) downloadBlob(file.value, file.value.name);
  }

  async function share() {
    const current = file.value;
    if (!current) return;
    sharing.value = true;
    try {
      const outcome = await shareFile(current, props.name || document.title);
      if (outcome !== "shared" && outcome !== "cancelled") downloadBlob(current, current.name);
    } finally {
      sharing.value = false;
    }
  }
</script>

<template>
  <Dialog :dialog-id="DialogID.PageQRCode">
    <DialogContent class="max-h-dvh overflow-y-auto">
      <DialogHeader>
        <DialogTitle>
          {{ $t("components.global.page_qr_code.page_url") }}
        </DialogTitle>
      </DialogHeader>
      <div v-if="hasAssetId" role="radiogroup" class="flex gap-2">
        <Button
          v-for="option in ['page', 'asset'] as const"
          :key="option"
          type="button"
          role="radio"
          size="sm"
          class="flex-1"
          :variant="source === option ? 'default' : 'outline'"
          :aria-checked="source === option"
          @click="source = option"
        >
          {{ t(`components.global.page_qr_code.${option === "page" ? "this_page" : "asset_id"}`) }}
        </Button>
      </div>
      <img
        v-if="open && target"
        :src="getQRCodeUrl(target)"
        class="mx-auto max-h-[60dvh] max-w-full"
        :alt="$t('components.global.page_qr_code.qr_alt')"
      />
      <div class="flex flex-wrap justify-end gap-2">
        <Button variant="outline" :disabled="!file" @click="download">
          <MdiDownload class="mr-2 size-4" />
          {{ t("components.global.page_qr_code.download_png") }}
        </Button>
        <Button :disabled="!file || sharing" @click="share">
          <MdiShareVariant class="mr-2 size-4" />
          {{ t("components.global.page_qr_code.share") }}
        </Button>
      </div>
    </DialogContent>
  </Dialog>

  <Tooltip>
    <TooltipTrigger as-child>
      <Button
        size="icon"
        :aria-label="$t('components.global.page_qr_code.qr_tooltip')"
        @click="openDialog(DialogID.PageQRCode)"
      >
        <MdiQrcode name="mdi-qrcode" aria-hidden="true" />
      </Button>
    </TooltipTrigger>
    <TooltipContent>
      {{ $t("components.global.page_qr_code.qr_tooltip") }}
    </TooltipContent>
  </Tooltip>
</template>
