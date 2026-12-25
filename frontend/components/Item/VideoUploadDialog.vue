<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { Button, buttonVariants } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { useConfirm } from "@/composables/use-confirm";
  import { toast } from "@/components/ui/sonner";
  import { exceedsUploadLimit, formatDuration, isVideoFile, isVideoTooLong } from "~/lib/attachments/media";
  import { AttachmentTypes } from "~~/lib/api/types/non-generated";
  import MdiVideo from "~icons/mdi/video";
  import MdiFolderPlayOutline from "~icons/mdi/folder-play-outline";
  import MdiDownload from "~icons/mdi/download";
  import MdiLoading from "~icons/mdi/loading";

  /** How long to wait for a preview's metadata before going on without it. */
  const METADATA_TIMEOUT_MS = 3000;

  const { t } = useI18n();
  const confirm = useConfirm();
  const { closeDialog, registerOpenDialogCallback } = useDialog();
  const uploader = useInjectedAttachmentUploader();
  const { busy, maxUploadMB } = uploader;

  // The picked file outlives the dialog being replaced or a failed upload: a
  // clip straight from the camera may exist nowhere else.
  const file = shallowRef<File | null>(null);
  const previewSrc = ref("");
  const duration = ref<number | null>(null);
  const metadataPending = ref(false);
  const options = shallowReactive<{ category: AttachmentTypes; form?: symbol }>({
    category: AttachmentTypes.Attachment,
  });

  const recordInput = ref<HTMLInputElement>();
  const chooseInput = ref<HTMLInputElement>();

  let metadataTimer: ReturnType<typeof setTimeout> | undefined;

  const tooLong = computed(() => duration.value !== null && isVideoTooLong(duration.value));
  const tooLarge = computed(() => !!file.value && exceedsUploadLimit(file.value.size, maxUploadMB.value));
  const sizeMB = computed(() => (file.value ? (file.value.size / (1024 * 1024)).toFixed(1) : "0"));

  function stopWaiting() {
    clearTimeout(metadataTimer);
    metadataPending.value = false;
  }

  function discard() {
    stopWaiting();
    if (previewSrc.value) {
      URL.revokeObjectURL(previewSrc.value);
    }
    previewSrc.value = "";
    file.value = null;
    duration.value = null;
  }

  function onPick(event: Event) {
    const input = event.target as HTMLInputElement;
    const picked = input.files?.[0];
    input.value = "";
    // A held clip is only dropped by Discard: it may be the only copy.
    if (!picked || file.value) {
      return;
    }
    if (!isVideoFile(picked)) {
      toast.error(t("components.item.video_upload.not_a_video"));
      return;
    }

    file.value = picked;
    previewSrc.value = URL.createObjectURL(picked);
    metadataPending.value = true;
    // Mobile Safari can put off loading until the video is tapped.
    metadataTimer = setTimeout(stopWaiting, METADATA_TIMEOUT_MS);
  }

  function onMetadata(event: Event) {
    const seconds = (event.target as HTMLVideoElement).duration;
    duration.value = Number.isFinite(seconds) ? seconds : null;
    stopWaiting();
  }

  async function upload() {
    if (!file.value) {
      return;
    }
    const sent = file.value;
    const result = await uploader.upload([sent], options.category, { form: options.form });
    if (result && result !== "busy" && result.uploaded > 0 && file.value === sent) {
      discard();
      closeDialog(DialogID.ItemVideoUpload);
    }
  }

  function close() {
    if (!busy.value) {
      discard();
    }
    closeDialog(DialogID.ItemVideoUpload);
  }

  // Discarding stays in the dialog, ready for another clip.
  function discardOrClose() {
    if (file.value && !busy.value) {
      discard();
    } else {
      close();
    }
  }

  // A stray tap must not throw the clip away.
  function keepOpen(event: Event) {
    if (file.value) {
      event.preventDefault();
    }
  }

  async function confirmLeaving() {
    if (!file.value) {
      return true;
    }
    const { isCanceled } = await confirm.open(t("components.item.video_upload.leave_confirm"));
    if (isCanceled) {
      return false;
    }
    close();
    return true;
  }

  onBeforeRouteLeave(confirmLeaving);
  onBeforeRouteUpdate((to, from) => ("id" in to.params && to.params.id === from.params.id ? true : confirmLeaving()));

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.ItemVideoUpload, params => {
      options.category = params.category;
      options.form = params.form;
    });

    onUnmounted(() => {
      cleanup();
      discard();
      // Otherwise it stays the active dialog and reopens, empty, on the next item.
      closeDialog(DialogID.ItemVideoUpload);
    });
  });
</script>

<template>
  <Dialog :dialog-id="DialogID.ItemVideoUpload">
    <DialogContent
      class="flex max-h-[90svh] w-[calc(100vw_-_1rem)] max-w-lg flex-col gap-3 overflow-y-auto p-4"
      disable-close
      @escape-key-down="keepOpen"
      @pointer-down-outside="keepOpen"
      @interact-outside="keepOpen"
    >
      <DialogHeader>
        <DialogTitle>{{ $t("components.item.video_upload.title") }}</DialogTitle>
        <DialogDescription>
          {{ $t("components.item.video_upload.max_length") }}
          <template v-if="maxUploadMB">
            {{ $t("components.item.video_upload.server_limit", { limit: maxUploadMB }) }}
            <span v-if="maxUploadMB < 100">{{ $t("components.item.video_upload.small_limit") }}</span>
          </template>
        </DialogDescription>
      </DialogHeader>

      <div class="grid grid-cols-2 gap-2">
        <Button type="button" variant="outline" class="h-12" :disabled="busy || !!file" @click="recordInput?.click()">
          <MdiVideo class="size-5" aria-hidden="true" />
          {{ $t("components.item.video_upload.record") }}
        </Button>
        <Button type="button" variant="outline" class="h-12" :disabled="busy || !!file" @click="chooseInput?.click()">
          <MdiFolderPlayOutline class="size-5" aria-hidden="true" />
          {{ $t("components.item.video_upload.choose") }}
        </Button>
      </div>
      <input
        ref="recordInput"
        hidden
        type="file"
        accept="video/*"
        capture="environment"
        data-testid="record-video-input"
        @change="onPick"
      />
      <input ref="chooseInput" hidden type="file" accept="video/*" data-testid="choose-video-input" @change="onPick" />

      <template v-if="file">
        <p class="text-sm text-foreground/70">{{ $t("components.item.video_upload.discard_to_replace") }}</p>
        <!-- eslint-disable-next-line vuejs-accessibility/media-has-caption -->
        <video
          :key="previewSrc"
          :src="previewSrc"
          class="max-h-[40svh] w-full rounded bg-black"
          controls
          playsinline
          preload="metadata"
          @loadedmetadata="onMetadata"
          @error="stopWaiting"
        />
        <p class="break-all text-sm">
          {{ file.name }} — {{ sizeMB }} MB<template v-if="duration !== null"
            >, {{ formatDuration(duration) }}</template
          >
        </p>
        <p v-if="!metadataPending && duration === null" class="text-sm text-foreground/70">
          {{ $t("components.item.video_upload.no_preview") }}
        </p>
        <p v-if="tooLong" role="alert" class="text-sm text-destructive">
          {{ $t("components.item.video_upload.too_long") }}
        </p>
        <p v-if="tooLarge" role="alert" class="text-sm text-destructive">
          {{ $t("components.item.upload_controls.failure.tooLarge", { name: file.name, limit: maxUploadMB ?? 0 }) }}
        </p>
        <a :class="buttonVariants({ variant: 'outline' })" :href="previewSrc" :download="file.name">
          <MdiDownload aria-hidden="true" />
          {{ $t("components.item.video_upload.save_to_device") }}
        </a>
      </template>

      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" @click="discardOrClose">
          {{ file && !busy ? $t("components.item.video_upload.discard") : $t("global.close") }}
        </Button>
        <Button
          v-write-guard
          type="button"
          :disabled="!file || busy || metadataPending || tooLong || tooLarge"
          @click="upload"
        >
          <MdiLoading v-if="busy" class="animate-spin" aria-hidden="true" />
          {{ $t("global.upload") }}
        </Button>
      </div>
    </DialogContent>
  </Dialog>
</template>
