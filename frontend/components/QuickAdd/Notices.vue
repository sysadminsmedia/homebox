<template>
  <div class="flex flex-col gap-3" aria-live="polite">
    <div
      v-for="pending in unresolved"
      :key="pending.saveId"
      class="flex flex-col gap-2 rounded-lg border-2 border-destructive bg-card p-4"
      data-testid="quick-add-unresolved"
    >
      <h2 class="font-semibold [overflow-wrap:anywhere]">
        {{ $t("pages.quick_add.unresolved.title", { name: pending.name }) }}
      </h2>
      <p class="text-sm">{{ $t("pages.quick_add.unresolved.guidance") }}</p>
      <NuxtLink class="underline" :to="searchFor(pending.name)">
        {{ $t("pages.quick_add.unresolved.search") }}
      </NuxtLink>
      <div class="flex flex-wrap gap-2">
        <Button type="button" @click="resolve(pending.saveId, true)">
          {{ $t("pages.quick_add.unresolved.created") }}
        </Button>
        <Button type="button" variant="outline" @click="resolve(pending.saveId, false)">
          {{ $t("pages.quick_add.unresolved.not_created") }}
        </Button>
      </div>
    </div>

    <div
      v-for="pending in interrupted"
      :key="pending.saveId"
      class="flex flex-col gap-2 rounded-lg border border-destructive bg-card p-4"
      data-testid="quick-add-interrupted"
    >
      <p class="[overflow-wrap:anywhere]">{{ $t("pages.quick_add.interrupted", { name: pending.name }) }}</p>
      <div class="flex flex-wrap items-center gap-3">
        <NuxtLink class="underline" :to="`/item/${pending.itemId}`">{{ $t("pages.quick_add.open_item") }}</NuxtLink>
        <Button type="button" variant="outline" size="sm" @click="quickAdd.dismiss(pending.saveId)">
          {{ $t("pages.quick_add.dismiss") }}
        </Button>
      </div>
    </div>

    <div
      v-for="report in reports"
      :key="report.saveId"
      class="flex flex-col gap-2 rounded-lg border border-destructive bg-card p-4"
      data-testid="quick-add-report"
    >
      <p class="[overflow-wrap:anywhere]">
        {{ $t(`pages.quick_add.report.${report.itemId ? "title" : "unsent"}`, { name: report.name }) }}
      </p>
      <ul class="flex flex-col gap-2">
        <template v-if="state.failedPhotos[report.saveId]">
          <li v-for="photo in state.failedPhotos[report.saveId]" :key="photo.id" class="flex items-center gap-2">
            <img :src="photo.fileBase64" alt="" class="size-14 rounded object-cover" />
            <span class="min-w-0 text-sm [overflow-wrap:anywhere]">{{ photo.photoName }}</span>
            <a class="shrink-0 text-sm underline" :href="photo.fileBase64" :download="photo.photoName">
              {{ $t("pages.quick_add.report.download") }}
            </a>
          </li>
        </template>
        <!-- After a reload only the names are left -->
        <template v-else>
          <li v-for="name in report.failedNames" :key="name" class="text-sm [overflow-wrap:anywhere]">{{ name }}</li>
        </template>
      </ul>
      <div class="flex flex-wrap items-center gap-3">
        <NuxtLink v-if="report.itemId" class="underline" :to="`/item/${report.itemId}`">
          {{ $t("pages.quick_add.open_item") }}
        </NuxtLink>
        <NuxtLink v-else class="underline" :to="searchFor(report.name)">
          {{ $t("pages.quick_add.unresolved.search") }}
        </NuxtLink>
        <Button type="button" variant="outline" size="sm" @click="quickAdd.dismiss(report.saveId)">
          {{ $t("pages.quick_add.dismiss") }}
        </Button>
      </div>
    </div>

    <p v-if="state.lastSaved" class="text-sm [overflow-wrap:anywhere]" data-testid="quick-add-last-saved">
      {{ $t("pages.quick_add.last_saved", { name: state.lastSaved.name }) }}
      <NuxtLink class="underline" :to="`/item/${state.lastSaved.itemId}`">
        {{ $t("pages.quick_add.open_item") }}
      </NuxtLink>
    </p>
  </div>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import { Button } from "~/components/ui/button";
  import type { QuickAdd } from "~/composables/use-quick-add";

  const props = defineProps<{ quickAdd: QuickAdd }>();
  const { state, unresolved, interrupted, reports } = props.quickAdd;

  const { t } = useI18n();
  async function resolve(saveId: string, created: boolean) {
    if (!(await props.quickAdd.resolve(saveId, created))) toast.error(t("pages.quick_add.toast.busy"));
  }

  // A leading "#" would search for an asset ID instead.
  const searchFor = (name: string) => ({ path: "/search", query: { q: name.replace(/^#+/, "") } });
</script>
