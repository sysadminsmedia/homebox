<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { Label } from "@/components/ui/label";
  import { Switch } from "@/components/ui/switch";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import BoxLabelWizard from "~/components/Box/LabelWizard.vue";
  import MdiDelete from "~icons/mdi/delete";
  import { MATCHING_MODES } from "~~/lib/box-code/match";
  import { findConflict, type LabelRule } from "~~/lib/box-code/rules";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();
  const confirm = useConfirm();
  const { rules, mode } = useBoxSettings();

  /** The open wizard: a new rule, or one being set up again. */
  const wizard = ref<{ rule?: LabelRule } | null>(null);

  function save(rule: LabelRule) {
    const exists = rules.value.some(r => r.id === rule.id);
    rules.value = exists ? rules.value.map(r => (r.id === rule.id ? rule : r)) : [...rules.value, rule];
    wizard.value = null;
    toast.success(t("box_code.labels.saved", { name: rule.name }));
  }

  function change(id: string, patch: Partial<LabelRule>) {
    rules.value = rules.value.map(r => (r.id === id ? { ...r, ...patch } : r));
  }

  function setEnabled(rule: LabelRule, enabled: boolean) {
    const conflict = enabled ? findConflict(rule, rules.value) : null;
    if (conflict) {
      toast.error(t(`box_code.wizard.error.${conflict.kind}`, { name: conflict.rule.name }));
      return;
    }
    change(rule.id, { enabled });
  }

  function rename(rule: LabelRule, event: Event) {
    const input = event.target as HTMLInputElement;
    const name = input.value.trim();
    if (name) change(rule.id, { name });
    else input.value = rule.name;
  }

  async function remove(rule: LabelRule) {
    const { isCanceled } = await confirm.open(t("box_code.labels.delete_confirm", { name: rule.name }));
    if (isCanceled) return;
    rules.value = rules.value.filter(r => r.id !== rule.id);
    if (wizard.value?.rule?.id === rule.id) wizard.value = null;
  }
</script>

<template>
  <BaseContainer class="flex flex-col gap-4">
    <Title>{{ t("box_code.labels.title") }}</Title>
    <BaseCard>
      <template #title>{{ t("box_code.labels.matching_title") }}</template>
      <div class="space-y-2 px-4 pb-4 sm:px-6">
        <Label for="box-matching-mode">{{ t("box_code.labels.matching_label") }}</Label>
        <Select v-model="mode">
          <SelectTrigger id="box-matching-mode">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="option in MATCHING_MODES" :key="option" :value="option">
              {{ t(`box_code.mode.${option}.name`) }}
            </SelectItem>
          </SelectContent>
        </Select>
        <p class="text-sm text-muted-foreground">{{ t(`box_code.mode.${mode}.description`) }}</p>
      </div>
    </BaseCard>

    <BaseCard>
      <template #title>{{ t("box_code.labels.title") }}</template>
      <div class="space-y-3 px-4 pb-4 sm:px-6">
        <p class="text-sm text-muted-foreground">{{ t("box_code.labels.description") }}</p>
        <ul v-if="rules.length" class="divide-y rounded-md border">
          <li v-for="rule in rules" :key="rule.id" class="flex flex-col gap-2 p-3">
            <div class="flex items-center gap-2">
              <Input
                :model-value="rule.name"
                :aria-label="t('box_code.wizard.name')"
                class="w-full"
                @change="rename(rule, $event)"
              />
              <Switch
                :model-value="rule.enabled"
                :aria-label="t('box_code.labels.enabled', { name: rule.name })"
                @update:model-value="value => setEnabled(rule, value)"
              />
            </div>
            <p class="break-all text-xs text-muted-foreground">
              {{ t(`box_code.pattern.${rule.pattern.type}`) }} · {{ rule.samples[0] }}
            </p>
            <div class="flex justify-end gap-2">
              <Button v-write-guard variant="outline" size="sm" @click="wizard = { rule }">{{
                t("box_code.labels.redo")
              }}</Button>
              <Button
                v-write-guard
                variant="destructive"
                size="icon"
                :aria-label="t('box_code.labels.delete', { name: rule.name })"
                @click="remove(rule)"
              >
                <MdiDelete aria-hidden="true" />
              </Button>
            </div>
          </li>
        </ul>
        <p v-else class="text-sm">{{ t("box_code.labels.none") }}</p>
        <Button v-if="!wizard" v-write-guard @click="wizard = {}">{{ t("box_code.labels.add") }}</Button>
      </div>
    </BaseCard>

    <BoxLabelWizard
      v-if="wizard"
      :key="wizard.rule?.id ?? 'new'"
      :rule="wizard.rule"
      :rules="rules"
      @save="save"
      @cancel="wizard = null"
    />
  </BaseContainer>
</template>
