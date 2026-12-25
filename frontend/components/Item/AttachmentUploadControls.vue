<script setup lang="ts">
  import { Button } from "@/components/ui/button";
  import { Label } from "@/components/ui/label";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { AttachmentTypes } from "~~/lib/api/types/non-generated";
  import MdiCamera from "~icons/mdi/camera";
  import MdiVideo from "~icons/mdi/video";
  import MdiPaperclip from "~icons/mdi/paperclip";
  import MdiLoading from "~icons/mdi/loading";

  const props = defineProps<{
    /** Draw "attach file" as the edit page's large drop area. */
    dropzone?: boolean;
    /** The edit form to save once the upload finishes. */
    form?: symbol;
  }>();

  const { openDialog } = useDialog();
  const uploader = useInjectedAttachmentUploader();
  const { busy, progress } = uploader;

  const category = ref<AttachmentTypes>(AttachmentTypes.Photo);
  const categories = Object.values(AttachmentTypes);
  const categoryId = useId();

  const photoInput = ref<HTMLInputElement>();
  const fileInput = ref<HTMLInputElement>();

  function onFiles(event: Event, type: AttachmentTypes) {
    const input = event.target as HTMLInputElement;
    const files = Array.from(input.files ?? []);
    // Cleared so that picking the same file again still fires change.
    input.value = "";
    uploader.upload(files, type, { form: props.form });
  }

  function recordVideo() {
    openDialog(DialogID.ItemVideoUpload, {
      params: { category: category.value, form: props.form },
    });
  }
</script>

<template>
  <div class="flex w-full flex-col gap-3">
    <div class="grid grid-cols-2 gap-2">
      <Button v-write-guard type="button" variant="outline" class="h-12" :disabled="busy" @click="photoInput?.click()">
        <MdiCamera class="size-5" aria-hidden="true" />
        {{ $t("components.item.upload_controls.add_photo") }}
      </Button>
      <Button v-write-guard type="button" variant="outline" class="h-12" :disabled="busy" @click="recordVideo">
        <MdiVideo class="size-5" aria-hidden="true" />
        {{ $t("components.item.upload_controls.record_video") }}
      </Button>
    </div>
    <input
      ref="photoInput"
      hidden
      type="file"
      accept="image/*"
      capture="environment"
      data-testid="add-photo-input"
      @change="onFiles($event, AttachmentTypes.Photo)"
    />

    <div class="flex flex-col gap-1">
      <Label :for="categoryId" class="px-1">{{ $t("components.item.upload_controls.category") }}</Label>
      <Select v-model:model-value="category">
        <SelectTrigger :id="categoryId" class="h-12">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem v-for="value in categories" :key="value" :value="value">
            {{ $t(`items.${value}`) }}
          </SelectItem>
        </SelectContent>
      </Select>
    </div>

    <button
      v-if="dropzone"
      v-write-guard
      type="button"
      data-link-type="attachment"
      class="grid min-h-24 w-full place-content-center border-2 border-dashed border-primary p-2 disabled:opacity-50"
      :disabled="busy"
      @click="fileInput?.click()"
    >
      {{ $t("items.drag_and_drop_or_paste") }}
    </button>
    <Button v-else v-write-guard type="button" class="h-12" :disabled="busy" @click="fileInput?.click()">
      <MdiPaperclip class="size-5" aria-hidden="true" />
      {{ $t("components.item.upload_controls.attach_file") }}
    </Button>
    <input
      ref="fileInput"
      hidden
      multiple
      type="file"
      data-testid="attach-file-input"
      @change="onFiles($event, category)"
    />

    <p v-if="busy" role="status" class="flex items-center justify-center gap-2 text-sm">
      <MdiLoading class="animate-spin" aria-hidden="true" />
      {{ $t("components.item.upload_controls.uploading", { current: progress.current, total: progress.total }) }}
    </p>
  </div>
</template>
