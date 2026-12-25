<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import QuickAddCapture from "~/components/QuickAdd/Capture.vue";
  import QuickAddNotices from "~/components/QuickAdd/Notices.vue";
  import QuickAddSetup from "~/components/QuickAdd/Setup.vue";

  const { t } = useI18n();

  definePageMeta({
    middleware: ["auth"],
  });
  useHead({
    title: computed(() => `HomeBox | ${t("menu.quick_add")}`),
  });

  const quickAdd = useQuickAdd();
  const { active } = quickAdd;
</script>

<template>
  <div>
    <BaseContainer class="flex max-w-2xl flex-col gap-4">
      <BaseSectionHeader as="h1">
        {{ $t("menu.quick_add") }}
        <template #description>{{ $t("pages.quick_add.description") }}</template>
      </BaseSectionHeader>
      <QuickAddNotices :quick-add="quickAdd" />
      <QuickAddCapture v-if="active" :quick-add="quickAdd" />
      <QuickAddSetup v-else :quick-add="quickAdd" />
    </BaseContainer>
  </div>
</template>
