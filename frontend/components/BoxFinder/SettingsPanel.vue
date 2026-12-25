<template>
  <div class="flex flex-col gap-4 text-sm">
    <section class="flex flex-col gap-2">
      <div class="flex items-center gap-3">
        <Switch id="box-finder-sound" v-model="prefs.sound" />
        <label for="box-finder-sound" class="grow font-medium">{{ t("box_finder.settings.sound") }}</label>
        <Button variant="outline" size="sm" :disabled="!prefs.sound" @click="emit('test', 'sound')">
          {{ t("box_finder.settings.test") }}
        </Button>
      </div>
      <label class="flex items-center gap-3">
        <span class="shrink-0">{{ t("box_finder.settings.volume") }}</span>
        <input
          type="range"
          class="grow accent-primary"
          min="0"
          max="100"
          step="5"
          :disabled="!prefs.sound"
          :value="prefs.volume"
          @input="prefs.volume = Number(($event.target as HTMLInputElement).value)"
        />
        <span class="w-10 text-right tabular-nums">{{ prefs.volume }}%</span>
      </label>
      <p class="text-xs text-muted-foreground">{{ t("box_finder.settings.silent_hint") }}</p>
    </section>

    <div class="flex items-center gap-3">
      <Switch id="box-finder-flash" v-model="prefs.flash" />
      <label for="box-finder-flash" class="grow font-medium">{{ t("box_finder.settings.flash") }}</label>
      <Button variant="outline" size="sm" :disabled="!prefs.flash" @click="emit('test', 'flash')">
        {{ t("box_finder.settings.test") }}
      </Button>
    </div>

    <div v-if="canVibrate" class="flex items-center gap-3">
      <Switch id="box-finder-vibrate" v-model="prefs.vibrate" />
      <label for="box-finder-vibrate" class="grow font-medium">{{ t("box_finder.settings.vibrate") }}</label>
      <Button variant="outline" size="sm" :disabled="!prefs.vibrate" @click="emit('test', 'vibrate')">
        {{ t("box_finder.settings.test") }}
      </Button>
    </div>
    <p v-else class="text-muted-foreground">{{ t("box_finder.settings.vibrate_unsupported") }}</p>

    <div v-if="hasTorch" class="flex items-center gap-3">
      <Switch id="box-finder-torch" v-model="prefs.torch" />
      <label for="box-finder-torch" class="grow font-medium">{{ t("box_finder.settings.torch") }}</label>
      <Button variant="outline" size="sm" :disabled="!prefs.torch" @click="emit('test', 'torch')">
        {{ t("box_finder.settings.test") }}
      </Button>
    </div>
    <p v-else class="text-muted-foreground">{{ t("box_finder.settings.torch_unsupported") }}</p>
  </div>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "@/components/ui/button";
  import { Switch } from "@/components/ui/switch";
  import type { TestKind } from "@/composables/use-box-feedback";
  import type { FeedbackPrefs } from "~~/lib/box-finder/preferences";

  const prefs = defineModel<FeedbackPrefs>("prefs", { required: true });

  defineProps<{
    canVibrate: boolean;
    hasTorch: boolean;
  }>();

  const emit = defineEmits<{
    test: [kind: TestKind];
  }>();

  const { t } = useI18n();
</script>
