<template>
  <section class="flex flex-col gap-3">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <p class="min-w-0 text-lg font-semibold [overflow-wrap:anywhere]" data-testid="quick-add-next-name">
        {{ $t("pages.quick_add.next_item", { name: nextName }) }}
      </p>
      <Button type="button" variant="outline" :disabled="locked" @click="quickAdd.setActive(false)">
        {{ $t("pages.quick_add.settings") }}
      </Button>
    </div>

    <div class="relative overflow-hidden rounded-lg bg-black">
      <video
        ref="videoElement"
        class="aspect-[3/4] max-h-[55dvh] w-full object-contain sm:aspect-[4/3]"
        :aria-label="$t('pages.quick_add.camera.preview')"
        autoplay
        muted
        playsinline
      />
      <div
        v-if="status !== 'live'"
        role="status"
        class="absolute inset-0 flex flex-col items-center justify-center gap-3 p-4 text-center text-white"
      >
        <p>{{ $t(`pages.quick_add.camera.${status}`) }}</p>
        <Button v-if="canRetry" type="button" variant="secondary" @click="camera.start()">
          {{ $t("pages.quick_add.camera.retry") }}
        </Button>
      </div>
    </div>

    <Button type="button" size="lg" class="h-16 text-lg" :disabled="!canShoot" @click="shoot">
      <MdiCamera class="mr-2 size-7" aria-hidden="true" />
      {{ $t("pages.quick_add.take_photo", { count: state.photos.length, max: MAX_PHOTOS }) }}
    </Button>

    <fieldset :disabled="blocked || full" class="flex min-w-0 flex-wrap gap-2">
      <!-- The file input is stacked on top of the button and is the real click target -->
      <div class="relative grow">
        <Button type="button" variant="outline" class="w-full" aria-hidden="true" tabindex="-1">
          {{ $t("pages.quick_add.choose_photos") }}
        </Button>
        <!-- android/force-camera-workaround keeps the camera among Android's choices -->
        <input
          type="file"
          class="absolute left-0 top-0 size-full cursor-pointer opacity-0 disabled:cursor-default"
          :aria-label="$t('pages.quick_add.choose_photos')"
          data-testid="quick-add-library"
          accept="image/png,image/jpeg,image/gif,image/avif,image/webp,android/force-camera-workaround"
          multiple
          @change="onPicked"
        />
      </div>
      <Button v-if="canPaste" type="button" variant="outline" data-testid="paste-image-button" @click="paste">
        <MdiContentPaste class="mr-1 size-5" aria-hidden="true" />
        {{ $t("global.paste_image") }}
      </Button>
    </fieldset>

    <ul v-if="state.photos.length > 0" class="grid grid-cols-3 gap-2 sm:grid-cols-5">
      <li v-for="(photo, index) in state.photos" :key="photo.id" class="flex flex-col gap-1">
        <img
          :src="photo.fileBase64"
          :alt="$t('pages.quick_add.photo_alt', { number: index + 1 })"
          class="aspect-[1/1] w-full rounded-md border object-cover"
          :class="{ 'ring-2 ring-primary': photo.primary }"
        />
        <div class="flex justify-between">
          <Button
            type="button"
            size="icon"
            :variant="photo.primary ? 'default' : 'outline'"
            :aria-pressed="photo.primary"
            :aria-label="$t('pages.quick_add.make_primary', { number: index + 1 })"
            :disabled="blocked"
            @click="quickAdd.makePrimary(photo.id)"
          >
            <MdiStar v-if="photo.primary" aria-hidden="true" />
            <MdiStarOutline v-else aria-hidden="true" />
          </Button>
          <Button
            type="button"
            size="icon"
            variant="destructive"
            :aria-label="$t('pages.quick_add.delete_photo', { number: index + 1 })"
            :disabled="blocked"
            @click="quickAdd.removePhoto(photo.id)"
          >
            <MdiDelete aria-hidden="true" />
          </Button>
        </div>
      </li>
    </ul>

    <p v-if="blockedReason" id="quick-add-blocked" role="status" class="text-sm text-muted-foreground">
      {{ blockedReason }}
    </p>
    <Button
      v-write-guard
      type="button"
      size="lg"
      :disabled="!!blockedReason"
      :aria-describedby="blockedReason ? 'quick-add-blocked' : undefined"
      @click="save"
    >
      <MdiLoading v-if="saving" class="mr-2 animate-spin" aria-hidden="true" />
      {{ $t("pages.quick_add.save") }}
    </Button>
  </section>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import { Button } from "~/components/ui/button";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { useCameraCapture } from "~/composables/use-camera-capture";
  import type { QuickAdd } from "~/composables/use-quick-add";
  import { MAX_PHOTOS } from "~/lib/quick-add/session";
  import MdiCamera from "~icons/mdi/camera";
  import MdiContentPaste from "~icons/mdi/content-paste";
  import MdiDelete from "~icons/mdi/delete";
  import MdiLoading from "~icons/mdi/loading";
  import MdiStar from "~icons/mdi/star";
  import MdiStarOutline from "~icons/mdi/star-outline";

  const props = defineProps<{ quickAdd: QuickAdd }>();
  const { state, nextName, problem, unresolved, saving, locked } = props.quickAdd;
  const { t } = useI18n();

  const camera = useCameraCapture();
  const { status } = camera;
  const videoElement = ref<HTMLVideoElement | null>(null);
  const canRetry = computed(() => !["idle", "starting", "unsupported"].includes(status.value));

  const blocked = computed(() => saving.value || unresolved.value.length > 0);
  const full = computed(() => state.photos.length + state.pendingSources >= MAX_PHOTOS);
  const canShoot = computed(() => status.value === "live" && !blocked.value && !full.value);

  /** Why the item cannot be saved right now; empty when it can. */
  const blockedReason = computed(() => {
    if (saving.value) return t("pages.quick_add.blocked.saving");
    if (unresolved.value.length > 0) return t("pages.quick_add.blocked.unresolved");
    if (state.pendingSources > 0) return t("pages.quick_add.blocked.photos_loading");
    if (state.photos.length === 0) return t("pages.quick_add.blocked.no_photos");
    if (problem.value) return t(`pages.quick_add.problem.${problem.value}`);
    return "";
  });

  async function add(source: File[] | Promise<File[]>) {
    const { refused, dropped, unreadable } = await props.quickAdd.addFiles(source);
    if (refused) toast.error(t(`pages.quick_add.blocked.${refused}`));
    if (dropped > 0) toast.warning(t("pages.quick_add.toast.too_many", { count: dropped, max: MAX_PHOTOS }));
    if (unreadable > 0) toast.error(t("pages.quick_add.toast.unreadable"));
  }

  // Not Form/PasteImageButton: that hands the images over only once the clipboard has
  // answered, and a save could start in between. The read itself has to count as pending.
  const canPaste = canReadClipboardImages();
  function paste() {
    void add(
      readClipboardImages().then(
        images => {
          if (images.length === 0) toast.error(t("items.toast.no_image_in_clipboard"));
          return images;
        },
        () => {
          toast.error(t("items.toast.clipboard_read_failed"));
          return [];
        }
      )
    );
  }

  function shoot() {
    const shot = camera.capture();
    if (!shot) {
      toast.error(t("pages.quick_add.toast.no_frame"));
      return;
    }
    void add(shot.then(file => [file]));
  }

  function onPicked(event: Event) {
    const input = event.target as HTMLInputElement;
    // The list is live, so copy it before the input is cleared.
    const files = Array.from(input.files ?? []);
    input.value = "";
    if (files.length > 0) void add(files);
  }

  async function save() {
    const outcome = await props.quickAdd.save();
    switch (outcome.kind) {
      case "saved":
        if (outcome.failed > 0) toast.warning(t("pages.quick_add.toast.saved_partly", { name: outcome.name }));
        else toast.success(t("pages.quick_add.toast.saved", { name: outcome.name }));
        break;
      case "busy":
        toast.error(t("pages.quick_add.toast.busy"));
        break;
      case "rejected":
        toast.error(t("pages.quick_add.toast.rejected"));
        break;
      case "unavailable":
        toast.error(t("pages.quick_add.toast.unavailable"));
        break;
      case "uncertain":
        toast.error(t("pages.quick_add.toast.uncertain"));
        break;
      case "invalid":
        toast.error(t(`pages.quick_add.problem.${outcome.problem}`));
        break;
    }
  }

  const { activeDialog } = useDialog();
  usePasteImage(files => {
    // A dialog with its own photo field gets the paste instead.
    if (!activeDialog.value) void add(files);
  });
  // The scanner opens its own camera stream, and phones give out only one.
  watch(activeDialog, (dialog, previous) => {
    if (dialog === DialogID.Scanner) camera.stop();
    else if (previous === DialogID.Scanner) void camera.start();
  });

  onMounted(() => {
    camera.video.value = videoElement.value;
    void camera.start();
  });
</script>
