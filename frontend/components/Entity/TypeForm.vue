<template>
  <form class="flex min-w-0 flex-col gap-4" @submit.prevent="$emit('submit')">
    <FormTextField
      v-model="form.name"
      :autofocus="true"
      :label="t('components.entityTypes.create_dialog.name_label')"
      :max-length="255"
      :min-length="1"
    />
    <div class="grid gap-4 sm:grid-cols-2">
      <ColorSelector
        v-model="form.color"
        :label="t('components.entityTypes.create_dialog.color_label')"
        :show-hex="true"
      />
      <IconSelector v-model="form.icon" :label="t('components.entityTypes.create_dialog.icon_label')" />
    </div>
    <TemplateSelector v-model="form.template" />

    <fieldset class="flex flex-col gap-2 border-t pt-4">
      <legend class="sr-only">{{ t("components.entityTypes.capabilities.title") }}</legend>
      <h3 class="text-sm font-medium">{{ t("components.entityTypes.capabilities.title") }}</h3>
      <FormCheckbox
        v-model="form.capabilities.canContain"
        :label="t('components.entityTypes.capabilities.can_contain')"
      />
      <FormCheckbox
        v-model="form.capabilities.needsParent"
        :label="t('components.entityTypes.capabilities.needs_parent')"
      />
      <h3 class="mt-2 text-sm font-medium">{{ t("components.entityTypes.capabilities.sections") }}</h3>
      <div class="grid gap-2 sm:grid-cols-2">
        <FormCheckbox
          v-for="section in sections"
          :key="section"
          v-model="form.capabilities[section]"
          :label="t(`components.entityTypes.capabilities.${section}`)"
        />
      </div>
      <p class="text-xs text-muted-foreground">{{ t("components.entityTypes.capabilities.hint") }}</p>
    </fieldset>

    <fieldset class="flex flex-col gap-2 border-t pt-4">
      <legend class="sr-only">{{ t("components.entityTypes.fields.title") }}</legend>
      <h3 class="text-sm font-medium">{{ t("components.entityTypes.fields.title") }}</h3>
      <div v-for="(field, i) in form.fields" :key="field.key" class="flex gap-2 rounded-md border p-2">
        <div class="flex flex-col">
          <Button
            type="button"
            variant="ghost"
            size="icon"
            class="size-7"
            :disabled="i === 0"
            :aria-label="t('components.entityTypes.fields.move_up')"
            @click="move(i, -1)"
          >
            <MdiChevronUp />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            class="size-7"
            :disabled="i === form.fields.length - 1"
            :aria-label="t('components.entityTypes.fields.move_down')"
            @click="move(i, 1)"
          >
            <MdiChevronDown />
          </Button>
        </div>
        <div class="grid min-w-0 grow gap-2 sm:grid-cols-3 sm:items-end">
          <FormTextField v-model="field.name" :label="t('global.name')" />
          <div class="flex flex-col gap-1.5">
            <Label class="px-1" :for="`field-kind-${field.key}`">{{ t("components.entityTypes.fields.kind") }}</Label>
            <!-- Values are stored by kind, so it is fixed once the field exists -->
            <Select
              :model-value="field.type"
              :disabled="!!field.id"
              @update:model-value="
                v => {
                  field.type = String(v);
                  field.defaultValue = '';
                }
              "
            >
              <SelectTrigger :id="`field-kind-${field.key}`">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="kind in fieldKinds" :key="kind" :value="kind">
                  {{ t(`components.entityTypes.fields.kinds.${kind}`) }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <FormCheckbox
            v-if="field.type === 'boolean'"
            :model-value="field.defaultValue === 'true'"
            :label="t('components.entityTypes.fields.default')"
            @update:model-value="(v: boolean) => (field.defaultValue = v ? 'true' : '')"
          />
          <FormDatePicker
            v-else-if="field.type === 'time'"
            :model-value="field.defaultValue"
            :label="t('components.entityTypes.fields.default')"
            @update:model-value="(v: string | null) => (field.defaultValue = v ?? '')"
          />
          <FormTextField
            v-else
            :model-value="field.defaultValue"
            :type="field.type === 'number' ? 'number' : 'text'"
            step="any"
            :label="t('components.entityTypes.fields.default')"
            @update:model-value="(v: string | number | null) => (field.defaultValue = String(v ?? ''))"
          />
          <FormCheckbox
            v-if="field.type !== 'boolean'"
            v-model="field.required"
            :label="t('components.entityTypes.fields.required')"
          />
        </div>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          class="size-7 shrink-0 text-destructive"
          :aria-label="t('global.remove')"
          @click="form.fields.splice(i, 1)"
        >
          <MdiDelete />
        </Button>
      </div>
      <p class="text-xs text-muted-foreground">{{ t("components.entityTypes.fields.hint") }}</p>
      <Button type="button" variant="outline" size="sm" class="self-start" @click="addField">
        <MdiPlus />
        {{ t("components.entityTypes.fields.add") }}
      </Button>
    </fieldset>

    <DialogFooter>
      <Button type="submit">{{ submitLabel }}</Button>
    </DialogFooter>
  </form>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import MdiChevronUp from "~icons/mdi/chevron-up";
  import MdiChevronDown from "~icons/mdi/chevron-down";
  import MdiDelete from "~icons/mdi/delete";
  import MdiPlus from "~icons/mdi/plus";
  import { Button } from "@/components/ui/button";
  import { DialogFooter } from "@/components/ui/dialog";
  import { Label } from "@/components/ui/label";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormCheckbox from "~/components/Form/Checkbox.vue";
  import FormDatePicker from "~/components/Form/DatePicker.vue";
  import ColorSelector from "@/components/Form/ColorSelector.vue";
  import IconSelector from "@/components/Form/IconSelector.vue";
  import TemplateSelector from "~/components/Template/Selector.vue";
  import { fieldKinds } from "~/lib/entities";
  import { newFieldRow, type EntityTypeForm } from "./type-form";

  const { t } = useI18n();

  const form = defineModel<EntityTypeForm>({ required: true });
  defineProps<{ submitLabel: string }>();
  defineEmits<{ submit: [] }>();

  const sections = ["quantity", "identification", "purchase", "warranty", "sold", "maintenance"] as const;

  function addField() {
    form.value.fields.push(newFieldRow());
  }

  function move(i: number, by: number) {
    const [field] = form.value.fields.splice(i, 1);
    form.value.fields.splice(i + by, 0, field!);
  }
</script>
