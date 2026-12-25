<template>
  <Card class="relative overflow-hidden" data-list-row>
    <div v-if="tableRow" class="absolute left-1 top-1 z-10">
      <Checkbox
        class="size-6 bg-accent hover:bg-background-accent"
        :model-value="tableRow.getIsSelected()"
        :aria-label="$t('components.item.view.selectable.select_card')"
        @update:model-value="tableRow.toggleSelected()"
      />
    </div>
    <NuxtLink :to="`/${item.entityType?.isLocation ? 'location' : 'item'}/${item.id}`">
      <div class="relative h-[200px]">
        <img
          v-if="imageUrl && objectContain"
          class="absolute h-[200px] w-full object-cover blur-md"
          loading="lazy"
          :src="imageUrl"
          alt=""
        />
        <img
          v-if="imageUrl"
          class="absolute h-[200px] w-full shadow-md"
          :class="objectContain ? 'object-contain' : 'object-cover'"
          loading="lazy"
          :src="imageUrl"
          :alt="item.name"
        />
      </div>
      <div class="col-span-4 flex grow flex-col gap-y-1 p-4 pt-2">
        <h2 class="line-clamp-2 text-ellipsis text-wrap text-lg font-bold">{{ item.name }}</h2>
        <p v-if="subtitle !== null" class="truncate text-sm text-muted-foreground" data-testid="card-subtitle">
          <span class="sr-only">{{ subtitleLabel }}: </span>{{ subtitle }}
        </p>
        <Separator class="mb-1" />
        <TooltipProvider :delay-duration="0">
          <div class="flex items-center gap-2">
            <Tooltip v-if="item.insured">
              <TooltipTrigger :aria-label="$t('global.insured')">
                <MdiShieldCheck class="size-5 text-primary" aria-hidden="true" />
              </TooltipTrigger>
              <TooltipContent>
                {{ $t("global.insured") }}
              </TooltipContent>
            </Tooltip>
            <Tooltip v-if="item.archived">
              <TooltipTrigger :aria-label="$t('global.archived')">
                <MdiArchive class="size-5 text-destructive" aria-hidden="true" />
              </TooltipTrigger>
              <TooltipContent>
                {{ $t("global.archived") }}
              </TooltipContent>
            </Tooltip>
            <div class="grow" />
            <Tooltip>
              <TooltipTrigger :aria-label="`${$t('global.quantity')}: ${item.quantity}`">
                <Badge>
                  {{ item.quantity }}
                </Badge>
              </TooltipTrigger>
              <TooltipContent>
                {{ $t("global.quantity") }}
              </TooltipContent>
            </Tooltip>
          </div>
        </TooltipProvider>
        <Markdown class="mb-2 line-clamp-3 text-ellipsis" :source="item.description" />
        <div class="-mr-1 mt-auto flex flex-wrap justify-end gap-2">
          <TagChip v-for="tag in itemTags" :key="tag.id" :tag="tag" size="sm" :ancestors="tag.ancestors" />
        </div>
      </div>
    </NuxtLink>
    <!-- Overlaid on the image rather than nested in the card link, since links can't contain links. -->
    <div v-if="item.parent || item.location" class="pointer-events-none absolute inset-x-0 top-0 h-[200px]">
      <div class="absolute inset-x-1 bottom-1 flex flex-wrap gap-1">
        <Badge
          v-if="item.parent"
          class="pointer-events-auto text-wrap bg-secondary text-secondary-foreground hover:bg-secondary/70 hover:underline"
        >
          <NuxtLink class="inline-flex min-h-6 items-center" :to="parentLink">
            {{ locationString }}
          </NuxtLink>
        </Badge>
        <Badge
          v-if="item.location"
          class="pointer-events-auto gap-1 text-wrap bg-secondary text-secondary-foreground hover:bg-secondary/70 hover:underline"
          :title="$t('items.own_location')"
        >
          <MdiMapMarkerOutline class="size-3 shrink-0" aria-hidden="true" />
          <NuxtLink class="inline-flex min-h-6 items-center" :to="`/location/${item.location.id}`">
            {{ ownLocationString }}
          </NuxtLink>
        </Badge>
      </div>
    </div>
  </Card>
</template>

<script setup lang="ts">
  import type { EntityOut, EntitySummary } from "~~/lib/api/types/data-contracts";
  import MdiShieldCheck from "~icons/mdi/shield-check";
  import MdiArchive from "~icons/mdi/archive";
  import MdiMapMarkerOutline from "~icons/mdi/map-marker-outline";
  import { Badge } from "@/components/ui/badge";
  import { Card } from "@/components/ui/card";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import { Separator } from "@/components/ui/separator";
  import Markdown from "@/components/global/Markdown.vue";
  import TagChip from "@/components/Tag/Chip.vue";
  import type { Row } from "@tanstack/vue-table";
  import { Checkbox } from "@/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import { cardSubtitle } from "~/lib/card-subtitle";

  const api = useUserApi();
  const preferences = useViewPreferences();
  const { t } = useI18n();

  const imageUrl = computed(() => {
    if (!props.item.imageId) {
      return "./no-image.jpg";
    }
    if (props.item.thumbnailId) {
      return api.authURL(`/entities/${props.item.id}/attachments/${props.item.thumbnailId}`);
    } else {
      return api.authURL(`/entities/${props.item.id}/attachments/${props.item.imageId}`);
    }
  });

  const itemTags = computed(() => {
    return useTagStore().withAncestors(props.item.tags);
  });

  const props = defineProps({
    item: {
      type: Object as () => EntityOut | EntitySummary,
      required: true,
    },
    locationFlatTree: {
      type: Array as () => FlatTreeItem[],
      required: false,
      default: () => [],
    },
    tableRow: {
      type: Object as () => Row<EntitySummary>,
      required: false,
      default: () => null,
    },
  });

  const subtitle = computed(() =>
    cardSubtitle(props.item, preferences.value.itemCardSubtitle, preferences.value.hideBlankCardSubtitle)
  );
  const subtitleLabel = computed(() =>
    t(preferences.value.itemCardSubtitle === "boxCode" ? "profile.lists.subtitle_box_code" : "items.asset_id")
  );

  const objectContain = computed(() => imageUrl.value !== "./no-image.jpg" && !preferences.value.legacyImageFit);

  const locationString = computed(
    () => props.locationFlatTree.find(l => l.id === props.item.parent?.id)?.treeString || props.item.parent?.name
  );

  // The parent can be an item, which lives under /item, not /location.
  const parentLink = computed(
    () => `/${props.item.parent?.entityType?.isLocation === false ? "item" : "location"}/${props.item.parent?.id}`
  );

  // Only set when the item is stored somewhere other than its parent item.
  const ownLocationString = computed(
    () => props.locationFlatTree.find(l => l.id === props.item.location?.id)?.treeString || props.item.location?.name
  );
</script>

<style lang="css"></style>
