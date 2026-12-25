<template>
  <form class="flex flex-col gap-4 rounded-lg border bg-card p-4 shadow-sm" @submit.prevent="start">
    <fieldset :disabled="locked" class="flex min-w-0 flex-col gap-4">
      <div class="flex flex-col gap-1">
        <Label for="quick-add-name" class="px-1">{{ $t("pages.quick_add.base_name") }}</Label>
        <Input
          id="quick-add-name"
          :model-value="config.baseName"
          :placeholder="$t('pages.quick_add.base_name_placeholder')"
          autocomplete="off"
          @update:model-value="value => quickAdd.configure({ baseName: String(value) })"
        />
      </div>

      <div class="flex flex-col gap-1">
        <Label for="quick-add-number" class="px-1">{{ $t("pages.quick_add.start_number") }}</Label>
        <Input
          id="quick-add-number"
          v-model="number"
          type="number"
          inputmode="numeric"
          min="0"
          step="1"
          @update:model-value="setNumber"
        />
      </div>

      <LocationSelector v-model="location" />

      <TagSelector
        :model-value="config.tagIds"
        :tags="tagStore.tags"
        @update:model-value="(value: string[]) => quickAdd.configure({ tagIds: value })"
      />

      <div class="flex flex-col gap-1">
        <Label for="quick-add-box-code" class="px-1">{{ $t("pages.quick_add.box_code") }}</Label>
        <Input
          id="quick-add-box-code"
          :model-value="config.boxCode"
          autocomplete="off"
          @update:model-value="value => quickAdd.configure({ boxCode: String(value) })"
        />
      </div>

      <FormCheckbox
        :model-value="config.followUpTag"
        :label="$t('pages.quick_add.follow_up_tag', { tag: FOLLOW_UP_TAG })"
        @update:model-value="(value: boolean) => quickAdd.configure({ followUpTag: value })"
      />
    </fieldset>

    <p v-if="problem" id="quick-add-problem" class="text-sm text-muted-foreground">
      {{ $t(`pages.quick_add.problem.${problem}`) }}
    </p>
    <p v-else class="text-sm">{{ $t("pages.quick_add.next_item", { name: nextName }) }}</p>

    <Button type="submit" size="lg" :disabled="!!problem" :aria-describedby="problem ? 'quick-add-problem' : undefined">
      {{ $t("pages.quick_add.start") }}
    </Button>
  </form>
</template>

<script setup lang="ts">
  import FormCheckbox from "~/components/Form/Checkbox.vue";
  import LocationSelector from "~/components/Location/Selector.vue";
  import TagSelector from "~/components/Tag/Selector.vue";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import { Label } from "~/components/ui/label";
  import type { QuickAdd } from "~/composables/use-quick-add";
  import { useQuickAddFields } from "~/composables/use-quick-add-fields";
  import { FOLLOW_UP_TAG } from "~/lib/quick-add/session";
  import { useTagStore } from "~/stores/tags";

  const props = defineProps<{ quickAdd: QuickAdd }>();
  const { config, problem, nextName, locked } = props.quickAdd;

  const tagStore = useTagStore();

  const { location, number, setNumber } = useQuickAddFields(props.quickAdd);

  function start() {
    if (!problem.value) props.quickAdd.setActive(true);
  }
</script>
