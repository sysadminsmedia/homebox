<template>
  <div v-for="(field, i) in fields" :key="definitions[i]?.id ?? i" :class="rowClass">
    <FormCheckbox
      v-if="field.type === 'boolean'"
      :model-value="field.textValue === 'true'"
      :label="label(i)"
      :inline="inline"
      @update:model-value="(v: boolean) => (field.textValue = String(v))"
    />
    <FormDatePicker
      v-else-if="field.type === 'time'"
      :model-value="field.textValue"
      :label="label(i)"
      :inline="inline"
      @update:model-value="(v: string | null) => (field.textValue = v ?? '')"
    />
    <FormTextField
      v-else
      :model-value="field.textValue"
      :type="field.type === 'number' ? 'number' : 'text'"
      step="any"
      :label="label(i)"
      :inline="inline"
      :max-length="field.type === 'number' ? -1 : 500"
      @update:model-value="(v: string | number | null) => (field.textValue = String(v ?? ''))"
    />
  </div>
</template>

<script setup lang="ts">
  import type { EntityFieldData, EntityTypeFieldData } from "~~/lib/api/types/data-contracts";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormCheckbox from "~/components/Form/Checkbox.vue";
  import FormDatePicker from "~/components/Form/DatePicker.vue";

  const props = defineProps<{
    // One value per definition, see splitFields
    fields: EntityFieldData[];
    definitions: EntityTypeFieldData[];
    inline?: boolean;
    rowClass?: string;
  }>();

  function label(i: number) {
    const def = props.definitions[i];
    return def?.required && def.type !== "boolean" ? `${def.name} *` : (def?.name ?? "");
  }
</script>
