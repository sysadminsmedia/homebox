<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "@/components/ui/button";
  import { type ValueGroup, barWidth } from "~~/lib/value/model";

  const props = defineProps<{
    title: string;
    hint: string;
    emptyLabel: string;
    groups: ValueGroup[];
    canGoUp: boolean;
    upLabel: string;
    money: (value: number) => string;
  }>();

  const emit = defineEmits<{ select: [id: string]; up: [] }>();

  const { t } = useI18n();

  const max = computed(() => Math.max(...props.groups.map(g => g.value), 1));

  const label = (group: ValueGroup) => {
    if (!group.id) return props.emptyLabel;
    return group.direct ? t("value.direct_items", { name: group.label }) : group.label;
  };
</script>

<template>
  <div class="rounded-lg border bg-card p-4 text-card-foreground shadow">
    <div class="flex items-center justify-between gap-2">
      <h2 class="text-lg font-medium">{{ title }}</h2>
      <Button v-if="canGoUp" size="sm" variant="outline" @click="emit('up')">{{ upLabel }}</Button>
    </div>
    <p class="mb-3 text-sm text-muted-foreground">{{ hint }}</p>
    <p v-if="groups.length === 0" class="text-sm">{{ $t("value.no_match") }}</p>
    <ul class="flex flex-col gap-2">
      <!-- On a phone the bar goes under the name, so long paths stay readable. -->
      <li
        v-for="group in groups"
        :key="group.id"
        class="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1 sm:grid-cols-[minmax(0,2fr)_3fr_auto]"
      >
        <component
          :is="group.id && !group.direct ? 'button' : 'span'"
          :type="group.id && !group.direct ? 'button' : undefined"
          class="min-w-0 break-words text-left text-sm"
          :class="{ 'hover:underline': group.id && !group.direct }"
          @click="group.id && !group.direct && emit('select', group.id)"
        >
          {{ label(group) }}
          <span class="block text-xs text-muted-foreground">
            {{ $t("value.records", { count: group.count }) }}
          </span>
        </component>
        <div
          class="order-last col-span-2 h-2 overflow-hidden rounded-full bg-muted sm:order-none sm:col-span-1"
          aria-hidden="true"
        >
          <div
            class="h-full rounded-full bg-primary"
            :style="{ width: barWidth(group.value, max), backgroundColor: group.color || undefined }"
          />
        </div>
        <span class="text-right text-sm font-medium tabular-nums">{{ money(group.value) }}</span>
      </li>
    </ul>
  </div>
</template>
