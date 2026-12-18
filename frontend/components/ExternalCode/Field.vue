<template>
  <div :class="inline ? 'sm:grid sm:grid-cols-4 sm:items-start sm:gap-4' : 'flex w-full flex-col gap-1.5'">
    <Label :for="inputId" class="flex w-full px-1" :class="{ 'py-2': inline }">
      {{ label || $t("external_code.label") }}
    </Label>

    <div :class="inline ? 'col-span-3 mt-2 flex flex-col gap-1.5' : 'flex flex-col gap-1.5'">
      <div class="flex gap-2">
        <Input
          :id="inputId"
          ref="inputRef"
          v-model="value"
          type="text"
          inputmode="text"
          autocomplete="off"
          autocapitalize="off"
          spellcheck="false"
          class="w-full font-mono"
          :maxlength="EXTERNAL_CODE_MAX_LENGTH"
          :aria-invalid="conflict || homeboxLink || tooLong ? 'true' : undefined"
          :aria-describedby="`${helpId} ${statusId}`"
          @keydown.enter.prevent="checkNow"
          @blur="checkNow"
        />
        <Button
          type="button"
          variant="outline"
          size="icon"
          class="shrink-0"
          :aria-label="scanning ? $t('external_code.field.stop_scan') : $t('external_code.field.scan')"
          :title="scanning ? $t('external_code.field.stop_scan') : $t('external_code.field.scan')"
          :aria-expanded="scanning"
          :aria-controls="panelId"
          @click="toggleScanner"
        >
          <MdiClose v-if="scanning" class="size-5" aria-hidden="true" />
          <MdiQrcodeScan v-else class="size-5" aria-hidden="true" />
        </Button>
      </div>

      <div v-if="scanning" :id="panelId" class="flex flex-col gap-2 rounded-md border p-2">
        <p
          v-if="scanner.errorMessage.value"
          class="rounded-md border border-destructive bg-destructive/10 px-2 py-1 text-sm [.theme-coffee_&]:text-destructive"
          role="alert"
        >
          {{ scanner.errorMessage.value }}
        </p>
        <!-- eslint-disable tailwindcss/no-custom-classname -->
        <video
          ref="videoRef"
          class="aspect-video w-full rounded bg-muted"
          muted
          playsinline
          :aria-label="$t('external_code.field.camera_preview')"
        />
        <!-- eslint-enable tailwindcss/no-custom-classname -->
        <Select v-if="scanner.sources.value.length > 1" v-model="scanner.selectedSource.value">
          <SelectTrigger class="w-full" :aria-label="$t('scanner.select_video_source')">
            <SelectValue :placeholder="$t('scanner.select_video_source')" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="source in scanner.sources.value" :key="source.deviceId" :value="source.deviceId">
              {{ source.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>

      <!-- e.g. the barcode the product data was looked up with: filled only on request,
           because a product barcode is shared by every copy of that product. -->
      <div v-if="suggestion && normalizeExternalCode(suggestion) !== value">
        <Button type="button" variant="outline" size="sm" @click="useSuggestion">
          <MdiBarcode class="mr-1 size-4" aria-hidden="true" />
          {{ $t("external_code.field.use_barcode", { code: suggestion }) }}
        </Button>
      </div>

      <p :id="helpId" class="px-1 text-xs text-muted-foreground">
        {{ $t("external_code.field.help") }}
      </p>

      <!-- Polite live region: announces scans and conflicts without moving focus. -->
      <!-- Conflict styled as a bordered note: text-destructive alone is too light
           for 4.5:1 contrast in most themes. The coffee theme's foreground is too
           dark on the red tint, so it keeps the red text there. -->
      <p
        :id="statusId"
        class="text-sm"
        :class="
          conflict || homeboxLink || tooLong
            ? 'rounded-md border border-destructive bg-destructive/10 px-2 py-1 [.theme-coffee_&]:text-destructive'
            : 'px-1'
        "
        role="status"
        aria-live="polite"
      >
        <template v-if="tooLong">{{ $t("external_code.too_long") }}</template>
        <template v-else-if="homeboxLink">{{ $t("external_code.homebox_link_not_allowed") }}</template>
        <template v-else-if="conflict">
          {{ $t("external_code.field.conflict") }}
          <NuxtLink :to="entityPath(conflict)" class="font-medium underline">{{ conflict.name }}</NuxtLink>
        </template>
        <template v-else-if="announcement">{{ announcement }}</template>
      </p>
    </div>
  </div>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import type { Result } from "@zxing/library";
  import type { EntityOut } from "~~/lib/api/types/data-contracts";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import { Label } from "~/components/ui/label";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "~/components/ui/select";
  import MdiQrcodeScan from "~icons/mdi/qrcode-scan";
  import MdiClose from "~icons/mdi/close";
  import MdiBarcode from "~icons/mdi/barcode";
  import { useCodeScanner } from "~/composables/use-code-scanner";
  import {
    EXTERNAL_CODE_MAX_LENGTH,
    externalCodeTooLong,
    entityPath,
    matchHomeboxLink,
    normalizeExternalCode,
    useExternalCodes,
  } from "~/composables/use-external-codes";

  const props = defineProps<{
    modelValue: string | null | undefined;
    /** The entity being edited; its own code is not a conflict. */
    entityId?: string;
    label?: string;
    inline?: boolean;
    /** Offered with a button, e.g. the barcode a product was imported from. */
    suggestion?: string;
  }>();

  const emit = defineEmits<{
    (e: "update:modelValue", value: string): void;
  }>();

  const { t } = useI18n();
  const { lookup } = useExternalCodes();

  const id = useId();
  const inputId = `external-code-${id}`;
  const helpId = `${inputId}-help`;
  const statusId = `${inputId}-status`;
  const panelId = `${inputId}-scanner`;

  const inputRef = ref<{ $el?: HTMLInputElement } | null>(null);
  const videoRef = ref<HTMLVideoElement>();
  const scanning = ref(false);
  const conflict = ref<EntityOut | null>(null);
  const announcement = ref("");

  const value = computed({
    get: () => props.modelValue ?? "",
    set: v => emit("update:modelValue", v),
  });

  /** Homebox's own labels open their page when scanned; they can't be codes. */
  const homeboxLink = computed(() => matchHomeboxLink(value.value) !== null);
  const tooLong = computed(() => externalCodeTooLong(value.value));

  function useSuggestion() {
    if (!props.suggestion) return;
    const code = normalizeExternalCode(props.suggestion);
    value.value = code;
    announcement.value = t("external_code.field.barcode_used", { code });
    void check(code);
    nextTick(focusInput);
  }

  // Only the latest lookup may update the UI.
  let lookupSeq = 0;
  async function check(code: string) {
    const seq = ++lookupSeq;
    const normalized = normalizeExternalCode(code);
    if (!normalized) {
      conflict.value = null;
      return;
    }
    const res = await lookup(normalized);
    // Only the latest lookup, and only while the field still holds that code.
    if (seq !== lookupSeq || normalizeExternalCode(value.value) !== normalized) return;
    conflict.value = res.status === "found" && res.entity.id !== props.entityId ? res.entity : null;
  }

  function checkNow() {
    void check(value.value);
  }

  // A changed value makes any pending lookup and the shown hint stale right
  // away; the new lookup itself is debounced.
  watch(value, (v, old) => {
    if (normalizeExternalCode(v) === normalizeExternalCode(old)) return;
    lookupSeq++;
    conflict.value = null;
  });
  watchDebounced(value, v => check(v), { debounce: 400, maxWait: 1500 });

  // Re-check when the form is reset or prefilled from outside (e.g. a scan
  // from the scanner dialog).
  watch(
    () => props.entityId,
    () => checkNow()
  );
  onMounted(checkNow);

  function focusInput() {
    const el = inputRef.value?.$el ?? document.getElementById(inputId);
    (el as HTMLInputElement | null)?.focus();
  }

  const scanner = useCodeScanner({
    video: videoRef,
    active: scanning,
    onResult: (result: Result) => {
      const code = normalizeExternalCode(result.getText());
      value.value = code;
      scanning.value = false;
      announcement.value = t("external_code.field.scanned", { code });
      void check(code);
      nextTick(focusInput);
    },
  });

  function toggleScanner() {
    announcement.value = "";
    scanning.value = !scanning.value;
    if (!scanning.value) {
      nextTick(focusInput);
    }
  }
</script>
