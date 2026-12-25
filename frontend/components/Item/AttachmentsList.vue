<template>
  <ul role="list" class="divide-y rounded-md border">
    <li
      v-for="attachment in attachments"
      :key="attachment.id"
      class="flex items-center justify-between py-3 pl-3 pr-4 text-sm"
    >
      <template v-if="isExternalURLAttachment(attachment)">
        <div class="flex w-0 flex-1 items-center">
          <MdiLinkVariant class="size-5 shrink-0 text-foreground/50" aria-hidden="true" />
          <a
            class="ml-2 w-0 flex-1 truncate text-primary underline"
            :href="attachment.path"
            target="_blank"
            rel="noopener noreferrer"
          >
            {{ attachment.title }}
          </a>
        </div>
        <div class="ml-4 flex shrink-0 gap-2">
          <TooltipProvider :delay-duration="0">
            <Tooltip>
              <TooltipTrigger as-child>
                <a
                  :class="buttonVariants({ size: 'icon' })"
                  :href="attachment.path"
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  <MdiOpenInNew />
                </a>
              </TooltipTrigger>
              <TooltipContent> {{ $t("components.item.attachments_list.open_new_tab") }} </TooltipContent>
            </Tooltip>
          </TooltipProvider>
        </div>
      </template>
      <template v-else>
        <div class="flex w-0 flex-1 items-center">
          <MdiPaperclip class="size-5 shrink-0 text-foreground/50" aria-hidden="true" />
          <span class="ml-2 w-0 flex-1 truncate"> {{ attachment.title }}</span>
        </div>
        <div class="ml-4 flex shrink-0 gap-2">
          <TooltipProvider v-if="isPdfAttachment(attachment)" :delay-duration="0">
            <Tooltip>
              <TooltipTrigger as-child>
                <Button size="icon" :aria-label="$t('items.edit.view_pdf')" @click="openPdfDialog(attachment)">
                  <MdiFileEyeOutline aria-hidden="true" />
                </Button>
              </TooltipTrigger>
              <TooltipContent> {{ $t("items.edit.view_pdf") }} </TooltipContent>
            </Tooltip>
          </TooltipProvider>
          <TooltipProvider v-if="isVideoAttachment(attachment)" :delay-duration="0">
            <Tooltip>
              <TooltipTrigger as-child>
                <Button size="icon" :aria-label="$t('items.edit.view_video')" @click="openVideoDialog(attachment)">
                  <MdiPlayCircleOutline aria-hidden="true" />
                </Button>
              </TooltipTrigger>
              <TooltipContent> {{ $t("items.edit.view_video") }} </TooltipContent>
            </Tooltip>
          </TooltipProvider>
          <TooltipProvider :delay-duration="0">
            <Tooltip>
              <TooltipTrigger as-child>
                <a
                  :class="buttonVariants({ size: 'icon' })"
                  :href="attachmentURL(attachment.id)"
                  :download="attachment.title"
                >
                  <MdiDownload />
                </a>
              </TooltipTrigger>
              <TooltipContent> {{ $t("components.item.attachments_list.download") }} </TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger as-child>
                <a :class="buttonVariants({ size: 'icon' })" :href="attachmentURL(attachment.id)" target="_blank">
                  <MdiOpenInNew />
                </a>
              </TooltipTrigger>
              <TooltipContent> {{ $t("components.item.attachments_list.open_new_tab") }} </TooltipContent>
            </Tooltip>
          </TooltipProvider>
        </div>
      </template>
    </li>
  </ul>
</template>

<script setup lang="ts">
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { isPdfAttachment } from "~/lib/pdf/is-pdf";
  import { isVideoAttachment } from "~/lib/attachments/media";
  import MdiPlayCircleOutline from "~icons/mdi/play-circle-outline";
  import MdiFileEyeOutline from "~icons/mdi/file-eye-outline";
  import type { ItemAttachment } from "~~/lib/api/types/data-contracts";
  import MdiPaperclip from "~icons/mdi/paperclip";
  import MdiLinkVariant from "~icons/mdi/link-variant";
  import MdiDownload from "~icons/mdi/download";
  import MdiOpenInNew from "~icons/mdi/open-in-new";
  import { Button, buttonVariants } from "@/components/ui/button";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";

  const props = defineProps({
    attachments: {
      type: Object as () => ItemAttachment[],
      required: true,
    },
    itemId: {
      type: String,
      required: true,
    },
  });

  const emit = defineEmits<{ deleted: [attachmentId: string] }>();

  const api = useUserApi();
  const { openDialog } = useDialog();

  function openPdfDialog(attachment: ItemAttachment) {
    openDialog(DialogID.ItemPdf, {
      params: { itemId: props.itemId, attachmentId: attachment.id, title: attachment.title },
      onClose: result => {
        if (result?.action === "delete") {
          emit("deleted", result.id);
        }
      },
    });
  }

  function openVideoDialog(attachment: ItemAttachment) {
    openDialog(DialogID.ItemVideo, {
      params: { itemId: props.itemId, attachmentId: attachment.id, title: attachment.title },
    });
  }

  function attachmentURL(attachmentId: string) {
    return api.authURL(`/entities/${props.itemId}/attachments/${attachmentId}`);
  }

  function isExternalURLAttachment(attachment: ItemAttachment) {
    if (attachment.mimeType === "link/url") {
      return true;
    }
    return attachment.path.startsWith("http://") || attachment.path.startsWith("https://");
  }
</script>

<style scoped></style>
