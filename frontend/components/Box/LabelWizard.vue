<!-- Teaches the app one kind of pre-printed label, in three steps. -->
<template>
  <BaseCard>
    <template #title>{{ rule ? $t("box_code.wizard.redo_title") : $t("box_code.wizard.title") }}</template>
    <form class="space-y-4 px-4 pb-4 sm:px-6" @submit.prevent="save">
      <section class="space-y-2">
        <h3 class="font-medium">{{ $t("box_code.wizard.step1") }}</h3>
        <BoxLabelSample v-model="first" :label="$t('box_code.wizard.first_label')" />
        <p v-if="first" class="break-all rounded-md bg-muted p-2 font-mono text-sm">{{ first }}</p>
      </section>

      <section v-if="first" class="space-y-2">
        <h3 class="font-medium">{{ $t("box_code.wizard.step2") }}</h3>
        <Label :for="codeId">{{ $t("box_code.wizard.code") }}</Label>
        <Input :id="codeId" v-model="code" autocomplete="off" />
        <div class="flex flex-wrap gap-2">
          <Button
            v-for="suggestion in codeSuggestions(first)"
            :key="suggestion"
            type="button"
            size="sm"
            :variant="suggestion === code ? 'default' : 'outline'"
            class="h-auto max-w-full whitespace-normal break-all"
            @click="code = suggestion"
          >
            {{ suggestion }}
          </Button>
        </div>
        <p v-if="inferred && 'pattern' in inferred" class="text-sm">
          {{ $t(`box_code.pattern.${inferred.pattern.type}`) }}
        </p>
        <p v-else-if="inferred" class="text-sm text-destructive" role="alert">
          {{ $t(`box_code.wizard.error.${inferred.error}`) }}
        </p>
      </section>

      <section v-if="inferred && 'pattern' in inferred" class="space-y-2">
        <h3 class="font-medium">{{ $t("box_code.wizard.step3") }}</h3>
        <BoxLabelSample v-model="second" :label="$t('box_code.wizard.second_label')" />
        <p v-if="verified && 'error' in verified" class="text-sm text-destructive" role="alert">
          {{ $t(`box_code.wizard.error.${verified.error}`) }}
        </p>
        <template v-else-if="verified">
          <p class="break-all text-sm">{{ $t("box_code.wizard.extracted", { code: verified.code }) }}</p>
          <p v-if="conflict" class="text-sm text-destructive" role="alert">
            {{ $t(`box_code.wizard.error.${conflict.kind}`, { name: conflict.rule.name }) }}
          </p>
          <template v-else>
            <Label :for="nameId">{{ $t("box_code.wizard.name") }}</Label>
            <Input :id="nameId" v-model="name" autocomplete="off" />
          </template>
        </template>
      </section>

      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" @click="emit('cancel')">{{ $t("global.cancel") }}</Button>
        <Button v-write-guard type="submit" :disabled="!candidate || !!conflict || !name.trim()">{{
          $t("global.save")
        }}</Button>
      </div>
    </form>
  </BaseCard>
</template>

<script setup lang="ts">
  import BaseCard from "@/components/Base/Card.vue";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { Label } from "@/components/ui/label";
  import BoxLabelSample from "~/components/Box/LabelSample.vue";
  import {
    codeSuggestions,
    extractCode,
    findConflict,
    inferPattern,
    verifyPattern,
    type LabelRule,
  } from "~~/lib/box-code/rules";

  const props = defineProps<{ rule?: LabelRule; rules: LabelRule[] }>();
  const emit = defineEmits<{ (e: "save", rule: LabelRule): void; (e: "cancel"): void }>();

  const codeId = useId();
  const nameId = useId();

  const first = ref(props.rule?.samples[0] ?? "");
  const second = ref(props.rule?.samples[1] ?? "");
  const code = ref(props.rule ? (extractCode(props.rule.pattern, props.rule.samples[0] ?? "") ?? "") : "");
  const name = ref(props.rule?.name ?? "");

  // crypto.randomUUID needs a secure context, which a plain-HTTP server is not.
  const id = props.rule?.id ?? `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;

  const inferred = computed(() => (first.value && code.value ? inferPattern(first.value, code.value) : null));
  const verified = computed(() => {
    const result = inferred.value;
    if (!result || !("pattern" in result) || !second.value) return null;
    return verifyPattern(result.pattern, first.value, code.value, second.value);
  });
  const candidate = computed<LabelRule | null>(() => {
    const result = verified.value;
    if (!result || !("pattern" in result)) return null;
    return {
      id,
      name: name.value.trim(),
      enabled: props.rule?.enabled ?? true,
      pattern: result.pattern,
      samples: [first.value.trim(), second.value.trim()],
    };
  });
  const conflict = computed(() => (candidate.value ? findConflict(candidate.value, props.rules) : null));

  function save() {
    if (candidate.value && !conflict.value && candidate.value.name) emit("save", candidate.value);
  }
</script>
