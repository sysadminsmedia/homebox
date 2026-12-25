<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import type { MaintenanceEntry, MaintenanceEntryWithDetails } from "~~/lib/api/types/data-contracts";
  import { MaintenanceFilterStatus } from "~~/lib/api/types/data-contracts";
  import type { StatsFormat } from "~~/components/global/StatCard/types";
  import MdiCheck from "~icons/mdi/check";
  import MdiDelete from "~icons/mdi/delete";
  import MdiEdit from "~icons/mdi/edit";
  import MdiCalendar from "~icons/mdi/calendar";
  import MdiPlus from "~icons/mdi/plus";
  import MdiWrenchClock from "~icons/mdi/wrench-clock";
  import MdiContentDuplicate from "~icons/mdi/content-duplicate";
  import MaintenanceEditModal from "~~/components/Maintenance/EditModal.vue";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import { Badge } from "@/components/ui/badge";
  import { Button, ButtonGroup } from "@/components/ui/button";
  import StatCard from "~/components/global/StatCard/StatCard.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import DateTime from "~/components/global/DateTime.vue";
  import Currency from "~/components/global/Currency.vue";
  import Markdown from "~/components/global/Markdown.vue";
  import { toast } from "@/components/ui/sonner";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { toDateOnlyString } from "~/lib/datelib/dateOnly";
  import { maintenanceUrgency, urgencyCounts } from "~~/lib/overview/maintenance";
  import { DialogID } from "../ui/dialog-provider/utils";

  const maintenanceFilterStatus = ref(MaintenanceFilterStatus.MaintenanceFilterStatusScheduled);

  const api = useUserApi();
  const { t } = useI18n();
  const confirm = useConfirm();
  const { openDialog } = useDialog();

  const props = defineProps({
    currentItemId: {
      type: String,
      default: undefined,
    },
  });

  const {
    data: maintenanceDataList,
    pending: listPending,
    refresh: refreshList,
  } = useAsyncData(
    // the collection-wide and per-item lists must not share data
    `maintenance-list-${props.currentItemId ?? "all"}`,
    async () => {
      const { data, error } =
        props.currentItemId !== undefined
          ? await api.items.maintenance.getLog(props.currentItemId, { status: maintenanceFilterStatus.value })
          : await api.maintenance.getAll({ status: maintenanceFilterStatus.value });
      return error ? [] : data;
    },
    {
      watch: [maintenanceFilterStatus],
    }
  );

  // The urgency counts cover every entry, whichever filter the list shows.
  const {
    data: allEntries,
    pending: summaryPending,
    refresh: refreshSummary,
  } = useAsyncData(`maintenance-summary-${props.currentItemId ?? "all"}`, async () => {
    const filters = { status: MaintenanceFilterStatus.MaintenanceFilterStatusBoth };
    const { data, error } =
      props.currentItemId !== undefined
        ? await api.items.maintenance.getLog(props.currentItemId, filters)
        : await api.maintenance.getAll(filters);
    return error ? null : data;
  });

  const { today, refresh: refreshToday } = useToday();

  function refresh() {
    refreshToday();
    refreshList();
    refreshSummary();
  }
  onPageVisible(refresh);

  const urgencyCards = computed(() => {
    if (!allEntries.value) return [];
    const counts = urgencyCounts(allEntries.value, today.value);
    return (["overdue", "upcoming", "completed"] as const).map(id => ({ id, count: counts[id] }));
  });

  const filterKey = () => `${props.currentItemId} ${maintenanceFilterStatus.value}`;
  onDataRefresh(
    maintenanceDataList,
    listPending,
    async () =>
      unwrap(
        props.currentItemId !== undefined
          ? await api.items.maintenance.getLog(props.currentItemId, { status: maintenanceFilterStatus.value })
          : await api.maintenance.getAll({ status: maintenanceFilterStatus.value })
      ),
    filterKey
  );
  // the urgency counts, and the day they are counted from
  onDataRefresh(
    allEntries,
    summaryPending,
    async () => {
      const filters = { status: MaintenanceFilterStatus.MaintenanceFilterStatusBoth };
      return unwrap(
        props.currentItemId !== undefined
          ? await api.items.maintenance.getLog(props.currentItemId, filters)
          : await api.maintenance.getAll(filters)
      );
    },
    () => props.currentItemId
  );
  onPageRefresh(async () => refreshToday());

  const isOverdue = (entry: MaintenanceEntry) => maintenanceUrgency(entry, today.value) === "overdue";

  const stats = computed(() => {
    console.log(maintenanceDataList);
    if (!maintenanceDataList.value) return [];

    const count = maintenanceDataList.value ? maintenanceDataList.value.length || 0 : 0;
    let total = 0;
    maintenanceDataList.value.forEach(item => {
      total += parseFloat(item.cost);
    });

    const average = count > 0 ? total / count : 0;

    return [
      {
        id: "count",
        title: t("maintenance.total_entries"),
        value: count,
        type: "number" as StatsFormat,
      },
      {
        id: "total",
        title: t("maintenance.total_cost"),
        value: total,
        type: "currency" as StatsFormat,
      },
      {
        id: "average",
        title: t("maintenance.monthly_average"),
        value: average,
        type: "currency" as StatsFormat,
      },
    ];
  });

  async function deleteEntry(id: string) {
    const result = await confirm.open(t("maintenance.modal.delete_confirmation"));
    if (result.isCanceled) {
      return;
    }

    const { error } = await api.maintenance.delete(id);

    if (error) {
      toast.error(t("maintenance.toast.failed_to_delete"));
      return;
    }
    refresh();
  }

  async function completeEntry(maintenanceEntry: MaintenanceEntry) {
    const { error } = await api.maintenance.update(maintenanceEntry.id, {
      name: maintenanceEntry.name,
      // Local YYYY-MM-DD — using a Date object would JSON-stringify to UTC and
      // shift the day for users east of UTC.
      completedDate: toDateOnlyString(new Date()),
      scheduledDate: (maintenanceEntry.scheduledDate as string) ?? "",
      description: maintenanceEntry.description,
      cost: maintenanceEntry.cost,
    });
    if (error) {
      toast.error(t("maintenance.toast.failed_to_update"));
    }
    refresh();
  }
</script>

<template>
  <section class="space-y-6">
    <div v-if="urgencyCards.length" class="grid grid-cols-3 gap-2 md:gap-6">
      <div
        v-for="card in urgencyCards"
        :key="card.id"
        :data-testid="`maintenance-urgency-${card.id}`"
        class="flex min-w-0 flex-col items-center rounded-lg bg-secondary p-2 text-center text-secondary-foreground shadow"
      >
        <h2 class="text-sm font-medium">{{ $t(`maintenance.urgency.${card.id}`) }}</h2>
        <span
          class="text-2xl font-bold tabular-nums"
          :class="{ 'text-destructive': card.id === 'overdue' && card.count > 0 }"
        >
          {{ card.count }}
        </span>
      </div>
    </div>
    <div class="grid grid-cols-1 gap-6 md:grid-cols-3">
      <StatCard v-for="stat in stats" :key="stat.id" :title="stat.title" :value="stat.value" :type="stat.type" />
    </div>
    <div class="flex">
      <ButtonGroup>
        <Button
          size="sm"
          :variant="
            maintenanceFilterStatus == MaintenanceFilterStatus.MaintenanceFilterStatusScheduled ? 'default' : 'outline'
          "
          @click="maintenanceFilterStatus = MaintenanceFilterStatus.MaintenanceFilterStatusScheduled"
        >
          {{ $t("maintenance.filter.scheduled") }}
        </Button>
        <Button
          size="sm"
          :variant="
            maintenanceFilterStatus == MaintenanceFilterStatus.MaintenanceFilterStatusCompleted ? 'default' : 'outline'
          "
          @click="maintenanceFilterStatus = MaintenanceFilterStatus.MaintenanceFilterStatusCompleted"
        >
          {{ $t("maintenance.filter.completed") }}
        </Button>
        <Button
          size="sm"
          :variant="
            maintenanceFilterStatus == MaintenanceFilterStatus.MaintenanceFilterStatusBoth ? 'default' : 'outline'
          "
          @click="maintenanceFilterStatus = MaintenanceFilterStatus.MaintenanceFilterStatusBoth"
        >
          {{ $t("maintenance.filter.both") }}
        </Button>
      </ButtonGroup>
      <Button
        v-if="props.currentItemId"
        v-write-guard
        class="ml-auto"
        size="sm"
        @click="
          openDialog(DialogID.EditMaintenance, {
            params: { type: 'create', itemId: props.currentItemId },
            onClose: result => {
              if (result) {
                refresh();
              }
            },
          })
        "
      >
        <MdiPlus />
        {{ $t("maintenance.list.new") }}
      </Button>
    </div>
  </section>
  <section>
    <!-- begin -->
    <MaintenanceEditModal ref="maintenanceEditModal" @changed="refresh" />
    <div class="container space-y-6">
      <BaseCard v-for="e in maintenanceDataList" :key="e.id" :class="{ 'border-destructive': isOverdue(e) }">
        <BaseSectionHeader class="border-b p-6">
          <span class="mb-2">
            <span v-if="!props.currentItemId">
              <NuxtLink class="hover:underline" :to="`/item/${(e as MaintenanceEntryWithDetails).itemID}/maintenance`">
                {{ (e as MaintenanceEntryWithDetails).itemName }}
              </NuxtLink>
              -
            </span>
            {{ e.name }}
          </span>
          <template #description>
            <div class="flex flex-wrap gap-2">
              <Badge v-if="isOverdue(e)" variant="destructive">{{ $t("maintenance.urgency.overdue") }}</Badge>
              <Badge v-if="validDate(e.completedDate)" variant="outline">
                <MdiCheck class="mr-2" />
                <DateTime :date="e.completedDate" format="human" datetime-type="date" />
              </Badge>
              <Badge v-else-if="validDate(e.scheduledDate)" variant="outline">
                <MdiCalendar class="mr-2" />
                <DateTime :date="e.scheduledDate" format="human" datetime-type="date" />
              </Badge>
              <TooltipProvider :delay-duration="0">
                <Tooltip>
                  <TooltipTrigger>
                    <Badge>
                      <Currency :amount="e.cost" />
                    </Badge>
                  </TooltipTrigger>
                  <TooltipContent> {{ $t("maintenance.modal.cost") }} </TooltipContent>
                </Tooltip>
              </TooltipProvider>
            </div>
          </template>
        </BaseSectionHeader>
        <div :class="{ 'p-6': e.description }">
          <Markdown :source="e.description" />
        </div>
        <ButtonGroup class="flex flex-wrap justify-end p-4">
          <Button
            size="sm"
            @click="
              openDialog(DialogID.EditMaintenance, {
                params: { type: 'update', maintenanceEntry: e },
                onClose: result => {
                  if (result) {
                    refresh();
                  }
                },
              })
            "
          >
            <MdiEdit />
            {{ $t("maintenance.list.edit") }}
          </Button>
          <Button
            v-if="!validDate(e.completedDate)"
            v-write-guard
            size="sm"
            variant="outline"
            @click="completeEntry(e)"
          >
            <MdiCheck />
            {{ $t("maintenance.list.complete") }}
          </Button>
          <Button
            v-write-guard
            size="sm"
            variant="outline"
            @click="
              openDialog(DialogID.EditMaintenance, {
                params: {
                  type: 'duplicate',
                  maintenanceEntry: e,
                  itemId: props.currentItemId ?? (e as MaintenanceEntryWithDetails).itemID,
                },
                onClose: result => {
                  if (result) {
                    refresh();
                  }
                },
              })
            "
          >
            <MdiContentDuplicate />
            {{ $t("maintenance.list.duplicate") }}
          </Button>
          <Button v-write-guard size="sm" variant="destructive" @click="deleteEntry(e.id)">
            <MdiDelete />
            {{ $t("maintenance.list.delete") }}
          </Button>
        </ButtonGroup>
      </BaseCard>
      <div v-if="props.currentItemId" class="hidden first:block">
        <button
          v-write-guard
          type="button"
          class="relative block w-full rounded-lg border-2 border-dashed p-12 text-center"
          @click="
            openDialog(DialogID.EditMaintenance, {
              params: { type: 'create', itemId: props.currentItemId },
              onClose: result => {
                if (result) {
                  refresh();
                }
              },
            })
          "
        >
          <MdiWrenchClock class="inline size-16" />
          <span class="mt-2 block text-sm font-medium text-foreground">
            {{ $t("maintenance.list.create_first") }}
          </span>
        </button>
      </div>
    </div>
  </section>
</template>
