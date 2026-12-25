<template>
  <BaseCard plain-title>
    <template #title>
      <BaseSectionHeader>
        <span> {{ $t("profile.product_lookup.title") }} </span>
        <template #description>
          {{ $t("profile.product_lookup.sub") }}
        </template>
      </BaseSectionHeader>
    </template>

    <div class="flex flex-col gap-4 border-t-2 p-4 sm:px-6">
      <Label class="flex cursor-pointer items-center justify-between gap-3">
        <span>{{ $t("profile.product_lookup.external") }}</span>
        <Switch :model-value="settings.external" @update:model-value="v => update({ external: v })" />
      </Label>
      <Label class="flex cursor-pointer items-center justify-between gap-3">
        <span>{{ $t("profile.product_lookup.images") }}</span>
        <Switch :model-value="settings.images" @update:model-value="v => update({ images: v })" />
      </Label>

      <fieldset class="flex flex-col gap-2">
        <legend class="mb-1 text-sm font-medium">
          {{ $t("profile.product_lookup.providers") }}
        </legend>
        <p class="text-xs text-muted-foreground">
          {{ $t("profile.product_lookup.providers_sub") }}
        </p>
        <ul class="flex flex-col gap-2">
          <li
            v-for="(provider, index) in settings.providers"
            :key="provider.id"
            class="flex min-w-0 items-center gap-2 rounded-md border p-2"
          >
            <label class="flex min-w-0 flex-1 items-center gap-2 text-sm">
              <Checkbox :model-value="provider.enabled" @update:model-value="v => toggle(index, v === true)" />
              <span class="truncate">{{ provider.id }}</span>
            </label>
            <Button
              size="icon"
              variant="outline"
              :disabled="index === 0"
              :aria-label="$t('profile.product_lookup.move_up', { provider: provider.id })"
              @click="move(index, -1)"
            >
              <MdiChevronUp class="size-4" />
            </Button>
            <Button
              size="icon"
              variant="outline"
              :disabled="index === settings.providers.length - 1"
              :aria-label="
                $t('profile.product_lookup.move_down', {
                  provider: provider.id,
                })
              "
              @click="move(index, 1)"
            >
              <MdiChevronDown class="size-4" />
            </Button>
          </li>
        </ul>
      </fieldset>
    </div>
  </BaseCard>
</template>

<script setup lang="ts">
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import { Button } from "~/components/ui/button";
  import { Checkbox } from "~/components/ui/checkbox";
  import { Label } from "~/components/ui/label";
  import { Switch } from "~/components/ui/switch";
  import MdiChevronDown from "~icons/mdi/chevron-down";
  import MdiChevronUp from "~icons/mdi/chevron-up";
  import { moveProvider, type ProductLookupSettings } from "~~/lib/product-lookup-settings";

  const settings = useProductLookupSettings();

  function update(change: Partial<ProductLookupSettings>) {
    settings.value = { ...settings.value, ...change };
  }

  function toggle(index: number, enabled: boolean) {
    update({
      providers: settings.value.providers.map((p, i) => (i === index ? { ...p, enabled } : p)),
    });
  }

  function move(index: number, delta: -1 | 1) {
    update({ providers: moveProvider(settings.value.providers, index, delta) });
  }
</script>
