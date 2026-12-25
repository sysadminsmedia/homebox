<!-- One label, scanned with the camera or pasted. -->
<template>
  <div class="space-y-2">
    <Label :for="id">{{ label }}</Label>
    <div class="flex gap-2">
      <Input :id="id" v-model="value" autocomplete="off" class="w-full" :placeholder="$t('box_code.wizard.paste')" />
      <Button type="button" variant="outline" class="shrink-0" @click="scanning = !scanning">
        {{ scanning ? $t("global.cancel") : $t("box_code.wizard.scan") }}
      </Button>
    </div>
    <BoxCameraScan v-if="scanning" @scanned="onScanned" />
  </div>
</template>

<script setup lang="ts">
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { Label } from "@/components/ui/label";
  import BoxCameraScan from "~/components/Box/CameraScan.vue";

  const value = defineModel<string>({ required: true });
  defineProps<{ label: string }>();

  const id = useId();
  const scanning = ref(false);

  function onScanned(text: string) {
    scanning.value = false;
    value.value = text;
  }
</script>
