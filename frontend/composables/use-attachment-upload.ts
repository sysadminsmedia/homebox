import type { InjectionKey, Ref } from "vue";
import { useI18n } from "vue-i18n";
import { toast } from "@/components/ui/sonner";
import { newestAttachment, uploadBatch, type UploadBatchResult } from "~/lib/attachments/upload";
import type { AttachmentTypes } from "~~/lib/api/types/non-generated";
import type { EntityOut, ItemAttachment } from "~~/lib/api/types/data-contracts";

export type StoredUpload = {
  /** Increases with every file, so a page can tell what is newer than its data. */
  seq: number;
  itemId: string;
  attachment: ItemAttachment;
};

export type FinishedBatch = {
  itemId: string;
  /** The edit form that started the batch and saves itself afterwards. */
  form?: symbol;
};

export type AttachmentUploader = ReturnType<typeof useAttachmentUploader>;

const uploaderKey: InjectionKey<AttachmentUploader> = Symbol("attachment-uploader");

/**
 * The upload state of one item page. It lives in the page that stays mounted
 * across the item's tabs, so a slow upload outlasts the controls that started
 * it. Components report nothing back: pages watch `stored`, `removed` and
 * `finished`. Each file is published as soon as the server has it, so nothing is
 * held back that could undo a later delete or rename.
 */
export function useAttachmentUploader(itemId: Ref<string>) {
  const { t } = useI18n();
  const api = useUserApi();
  const publicApi = usePublicApi();
  const { readOnly } = useConnectivity();

  const busy = ref(false);
  const progress = reactive({ current: 0, total: 0 });
  const stored = shallowRef<StoredUpload | null>(null);
  const finished = shallowRef<FinishedBatch | null>(null);
  const removed = shallowRef<{ attachmentId: string } | null>(null);
  const maxUploadMB = ref<number | null>(null);
  const history: StoredUpload[] = [];
  const removedIds = new Set<string>();

  onMounted(async () => {
    try {
      const { data, error } = await publicApi.status();
      if (!error && data.maxUploadSize > 0) {
        maxUploadMB.value = data.maxUploadSize;
      }
    } catch {
      // Without the limit, the server's own answer is the only check.
    }
  });

  async function upload(
    files: File[] | null,
    category: AttachmentTypes,
    { form }: { form?: symbol } = {}
  ): Promise<UploadBatchResult | "busy" | null> {
    if (!files || files.length === 0) {
      return null;
    }
    // Every way in ends here, including dropped and pasted files, which have no button to disable.
    if (readOnly.value) {
      toast.error(t("offline.write_blocked"), { id: "offline-read-only" });
      return null;
    }
    if (busy.value) {
      toast.error(t("components.item.upload_controls.busy"));
      return "busy";
    }

    const id = itemId.value;
    busy.value = true;
    try {
      const result = await uploadBatch<EntityOut>(files, category, {
        send: (file, type) => api.items.attachments.add(id, file, file.name, type),
        maxUploadMB: maxUploadMB.value,
        onStored: entity => {
          const attachment = newestAttachment(entity.attachments);
          if (attachment) {
            stored.value = { seq: history.length + 1, itemId: id, attachment };
            history.push(stored.value);
          }
        },
        onProgress: (current, total) => Object.assign(progress, { current, total }),
      });

      for (const { name, reason } of result.failures) {
        toast.error(t(`components.item.upload_controls.failure.${reason}`, { name, limit: maxUploadMB.value ?? 0 }));
      }

      if (result.uploaded > 0) {
        toast.success(t("items.toast.attachment_uploaded"));
        finished.value = { itemId: id, form };
      }
      return result;
    } finally {
      busy.value = false;
    }
  }

  /** Tells whichever tab is mounted that an attachment is gone. */
  function remove(attachmentId: string) {
    removedIds.add(attachmentId);
    removed.value = { attachmentId };
  }

  /** Uploads newer than `seq`, for a page whose data was fetched before them. */
  function storedSince(seq: number, forItem: string): ItemAttachment[] {
    return history
      .filter(entry => entry.seq > seq && entry.itemId === forItem && !removedIds.has(entry.attachment.id))
      .map(entry => entry.attachment);
  }

  const uploader = { busy, progress, stored, finished, removed, maxUploadMB, upload, remove, storedSince };
  provide(uploaderKey, uploader);
  return uploader;
}

export function useInjectedAttachmentUploader(): AttachmentUploader {
  const uploader = inject(uploaderKey);
  if (!uploader) {
    throw new Error("no attachment uploader provided");
  }
  return uploader;
}
