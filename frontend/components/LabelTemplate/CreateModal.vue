<template>
  <BaseModal :dialog-id="DialogID.CreateLabelTemplate" :title="$t('components.label_template.create_modal.title')">
    <!-- Converted units rarely land on the inputs' step, so native validation is off. -->
    <form class="flex flex-col gap-4" novalidate @submit.prevent="handleSubmit">
      <div class="space-y-2">
        <Label for="name">{{ $t("components.label_template.form.name") }}</Label>
        <Input id="name" v-model="form.name" :placeholder="$t('components.label_template.form.name_placeholder')" />
      </div>

      <div class="space-y-2">
        <Label for="description">{{ $t("components.label_template.form.description") }}</Label>
        <Textarea
          id="description"
          v-model="form.description"
          :placeholder="$t('components.label_template.form.description_placeholder')"
          rows="2"
        />
      </div>

      <div class="space-y-2">
        <Label for="starter">{{ $t("components.label_template.create_modal.start_from") }}</Label>
        <Select :model-value="starter" @update:model-value="handleStarterChange">
          <SelectTrigger id="starter">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="blank">{{ $t("components.label_template.create_modal.starter_blank") }}</SelectItem>
            <SelectItem v-for="s in STARTERS" :key="s.key" :value="s.key">
              {{ $t(`components.label_template.create_modal.starter_${s.key}`) }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div class="space-y-2">
        <Label for="preset">{{ $t("components.label_template.form.label_preset") }}</Label>
        <Select :model-value="form.preset || 'none'" @update:model-value="handlePresetChange">
          <SelectTrigger id="preset">
            <SelectValue :placeholder="$t('components.label_template.form.preset_placeholder')" />
          </SelectTrigger>
          <SelectContent class="max-h-80">
            <SelectItem value="none">{{ $t("components.label_template.form.preset_custom") }}</SelectItem>
            <template v-for="group in presetGroups" :key="`${group.brand}-${group.category}`">
              <div class="px-2 py-1.5 text-xs font-semibold text-muted-foreground">
                {{ group.label }}
              </div>
              <SelectItem v-for="preset in group.presets" :key="preset.key" :value="preset.key">
                {{ preset.name }}
                <span v-if="preset.twoColor" class="ml-1 font-medium text-red-600 dark:text-red-400">
                  {{ $t("components.label_template.form.two_color") }}
                </span>
                <span class="text-muted-foreground">
                  ({{
                    preset.continuous
                      ? $t("components.label_template.form.size_continuous", {
                          width: measurement.format(preset.tapeMm || preset.width),
                        })
                      : $t("components.label_template.form.size_die_cut", {
                          size: measurement.formatSize(preset.width, preset.height),
                        })
                  }})
                </span>
              </SelectItem>
            </template>
          </SelectContent>
        </Select>
        <p class="text-xs text-muted-foreground">
          <template v-if="selectedPreset?.sheetLayout">
            {{
              $t("components.label_template.form.sheet_preset_hint", {
                cols: selectedPreset.sheetLayout.columns,
                rows: selectedPreset.sheetLayout.rows,
              })
            }}
          </template>
          <template v-else-if="selectedPreset?.twoColor">
            {{ $t("components.label_template.form.two_color_hint") }}
          </template>
          <template v-else-if="selectedPreset?.continuous">
            {{ $t("components.label_template.form.continuous_hint") }}
          </template>
          <template v-else-if="selectedPreset">
            {{ $t("components.label_template.form.die_cut_hint") }}
          </template>
          <template v-else>
            {{ $t("components.label_template.form.preset_hint") }}
          </template>
        </p>
      </div>

      <div class="grid grid-cols-2 gap-4">
        <div class="space-y-2">
          <Label for="width">{{ $t("components.label_template.form.width") }}</Label>
          <LabelTemplateMeasurementInput id="width" v-model="form.width" :min="1" :disabled="isWidthLocked" />
        </div>
        <div class="space-y-2">
          <Label for="height">{{ $t("components.label_template.form.height") }}</Label>
          <LabelTemplateMeasurementInput id="height" v-model="form.height" :min="1" :disabled="isHeightLocked" />
        </div>
      </div>

      <div class="space-y-2">
        <Label for="dpi">{{ $t("components.label_template.form.dpi") }}</Label>
        <Select :model-value="String(form.dpi)" :disabled="isTape" @update:model-value="v => (form.dpi = Number(v))">
          <SelectTrigger id="dpi">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="150">{{ $t("components.label_template.form.dpi_option", { dpi: 150 }) }}</SelectItem>
            <SelectItem value="180">{{ $t("components.label_template.form.dpi_option", { dpi: 180 }) }}</SelectItem>
            <SelectItem value="203">{{ $t("components.label_template.form.dpi_option", { dpi: 203 }) }}</SelectItem>
            <SelectItem value="300">{{
              $t("components.label_template.form.dpi_recommended", { dpi: 300 })
            }}</SelectItem>
            <SelectItem value="600">{{ $t("components.label_template.form.dpi_option", { dpi: 600 }) }}</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div class="flex items-center justify-between">
        <div class="space-y-0.5">
          <Label for="shared">{{ $t("components.label_template.form.share_with_group") }}</Label>
          <p class="text-xs text-muted-foreground">
            {{ $t("components.label_template.form.share_description") }}
          </p>
        </div>
        <Switch id="shared" v-model="form.isShared" />
      </div>

      <div class="flex justify-end gap-2 pt-2">
        <Button type="button" variant="outline" @click="closeDialog(DialogID.CreateLabelTemplate)">
          {{ $t("global.cancel") }}
        </Button>
        <Button v-write-guard type="submit" :disabled="isSubmitting">
          {{ $t("global.create") }}
        </Button>
      </div>
    </form>
  </BaseModal>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { Label } from "@/components/ui/label";
  import { Textarea } from "@/components/ui/textarea";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { Switch } from "@/components/ui/switch";
  import { useDialog, DialogID } from "@/components/ui/dialog-provider/utils";
  import BaseModal from "@/components/App/CreateModal.vue";
  import type { LabelTemplateCreate, LabelmakerLabelPreset } from "~/lib/api/types/data-contracts";
  import LabelTemplateMeasurementInput from "~/components/LabelTemplate/MeasurementInput.vue";
  import { withAutoLength } from "~/components/LabelTemplate/auto-length";
  import STARTERS from "~/components/LabelTemplate/starters.json";

  const emit = defineEmits<{
    created: [id: string];
  }>();

  const { t } = useI18n();
  const { closeDialog, registerOpenDialogCallback } = useDialog();
  const { create } = useLabelTemplateActions();
  const measurement = useMeasurement();
  const api = useUserApi();

  const form = reactive<LabelTemplateCreate>({
    name: "",
    description: "",
    width: 62,
    height: 29,
    preset: "",
    isShared: false,
    outputFormat: "png",
    dpi: 300,
    canvasData: {},
    offsetX: 0,
    offsetY: 0,
  });

  const isSubmitting = ref(false);
  const labelPresets = ref<LabelmakerLabelPreset[]>([]);

  // Fetch label presets on mount
  onMounted(async () => {
    try {
      const { data, error } = await api.labelTemplates.getPresets();
      if (!error && data) {
        labelPresets.value = data;
      }
    } catch {
      // Silently fail - presets are optional
    }
  });

  // Categorize a preset
  type PresetCategory = "sheet" | "continuous" | "die-cut";
  function getPresetCategory(preset: LabelmakerLabelPreset): PresetCategory {
    if (preset.sheetLayout) return "sheet";
    if (preset.continuous) return "continuous";
    return "die-cut";
  }

  // Group presets by brand and category
  interface PresetGroup {
    brand: string;
    category: PresetCategory;
    label: string;
    presets: LabelmakerLabelPreset[];
  }

  const presetGroups = computed(() => {
    const groups: PresetGroup[] = [];
    const brandMap: Record<string, Record<PresetCategory, LabelmakerLabelPreset[]>> = {};

    for (const preset of labelPresets.value) {
      const brand = preset.brand || t("components.label_template.form.brand_custom");
      const category = getPresetCategory(preset);

      if (!brandMap[brand]) {
        brandMap[brand] = { sheet: [], continuous: [], "die-cut": [] };
      }
      brandMap[brand][category].push(preset);
    }

    // Sort presets within each category
    for (const brand of Object.keys(brandMap)) {
      const brandCategories = brandMap[brand];
      if (!brandCategories) continue;
      for (const category of Object.keys(brandCategories) as PresetCategory[]) {
        const presets = brandCategories[category];
        if (presets) {
          presets.sort((a, b) => a.name.localeCompare(b.name));
        }
      }
    }

    // Define brand order
    const brandOrder = ["Avery", "Brother", "Dymo", "Brady", "Zebra", t("components.label_template.form.brand_custom")];
    const categoryLabels: Record<PresetCategory, string> = {
      sheet: t("components.label_template.form.sheet_labels"),
      continuous: t("components.label_template.form.continuous_labels"),
      "die-cut": t("components.label_template.form.die_cut_labels"),
    };
    const categoryOrder: PresetCategory[] = ["sheet", "die-cut", "continuous"];

    // Build ordered groups
    const orderedBrands = [...brandOrder];
    for (const brand of Object.keys(brandMap)) {
      if (!orderedBrands.includes(brand)) {
        orderedBrands.push(brand);
      }
    }

    for (const brand of orderedBrands) {
      const brandCategories = brandMap[brand];
      if (!brandCategories) continue;

      for (const category of categoryOrder) {
        const presets = brandCategories[category];
        if (presets && presets.length > 0) {
          groups.push({
            brand,
            category,
            label: `${brand} - ${categoryLabels[category]}`,
            presets,
          });
        }
      }
    }

    return groups;
  });

  // Get the currently selected preset
  const selectedPreset = computed(() => {
    if (!form.preset) return null;
    return labelPresets.value.find(p => p.key === form.preset) || null;
  });
  const isTape = computed(() => !!selectedPreset.value?.tapeMm);

  // Determine if width should be locked (preset selected)
  const isWidthLocked = computed(() => {
    return !!selectedPreset.value && !selectedPreset.value.tapeMm;
  });

  // Determine if height should be locked (non-continuous preset selected)
  const isHeightLocked = computed(() => {
    return selectedPreset.value ? !!selectedPreset.value.tapeMm || !selectedPreset.value.continuous : false;
  });

  function handlePresetChange(value: unknown) {
    const v = String(value || "");

    if (v === "none" || v === "custom") {
      form.preset = "";
      // Don't reset dimensions - let user keep custom values
      return;
    }

    form.preset = v;
    form.canvasData = {};
    starter.value = "blank";

    // Find the preset and update dimensions
    const preset = labelPresets.value.find(p => p.key === v);
    if (preset) {
      form.width = preset.width;

      if (preset.tapeMm) {
        form.height = preset.height;
        form.dpi = 180;
        form.canvasData = withAutoLength({}, true);
      } else if (!preset.continuous) {
        // Die-cut/sheet labels: set fixed height
        form.height = preset.height;
      }
      // For continuous, keep the current height or set a reasonable default
      else if (form.height < 10) {
        form.height = preset.height || 29; // Default minimum height
      }
    }
  }

  const starter = ref("blank");

  function handleStarterChange(value: unknown) {
    const chosen = STARTERS.find(s => s.key === value);
    if (!chosen) {
      resetDesign();
      return;
    }
    starter.value = chosen.key;
    form.preset = chosen.preset;
    form.width = chosen.width;
    form.height = chosen.height;
    form.dpi = chosen.dpi;
    // The editor changes canvas data in place, so hand it a copy.
    form.canvasData = JSON.parse(JSON.stringify(chosen.canvasData));
    form.name ||= t(`components.label_template.create_modal.starter_${chosen.key}`);
  }

  function resetDesign() {
    starter.value = "blank";
    form.width = 62;
    form.height = 29;
    form.preset = "";
    form.dpi = 300;
    form.canvasData = {};
  }

  async function handleSubmit() {
    if (!form.name.trim()) {
      toast.error(t("components.label_template.validation.name_required"));
      return;
    }

    isSubmitting.value = true;

    try {
      const template = await create(form);
      if (template) {
        toast.success(t("components.label_template.toast.created"));
        emit("created", template.id);
        closeDialog(DialogID.CreateLabelTemplate);
        resetForm();

        // Navigate to editor
        navigateTo(`/label-templates/${template.id}/edit`);
      }
    } catch {
      toast.error(t("components.label_template.toast.create_failed"));
    } finally {
      isSubmitting.value = false;
    }
  }

  function resetForm() {
    form.name = "";
    form.description = "";
    resetDesign();
    form.isShared = false;
    form.outputFormat = "png";
  }

  registerOpenDialogCallback(DialogID.CreateLabelTemplate, () => {
    resetForm();
  });
</script>
