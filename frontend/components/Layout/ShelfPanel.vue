<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "@/components/ui/button";
  import { toast } from "@/components/ui/sonner";
  import MdiChevronUp from "~icons/mdi/chevron-up";
  import MdiChevronDown from "~icons/mdi/chevron-down";
  import MdiChevronLeft from "~icons/mdi/chevron-left";
  import MdiChevronRight from "~icons/mdi/chevron-right";
  import { moveBy, moveTo } from "~~/lib/map/order";
  import type { EntityFieldData, EntityUpdate } from "~~/lib/api/types/data-contracts";
  import { orderChanges, orderOf, sortByOrder, withOrderField } from "~~/lib/map/mapOrder";

  const props = defineProps<{ rackId: string; rackName: string }>();
  const emit = defineEmits<{ close: [] }>();

  const { t } = useI18n();
  const api = useUserApi();

  type Row = { id: string; name: string; order: number };
  // A bin on a shelf, with what is in it.
  type Bin = Row & { contents: Row[] };
  type Shelf = Row & { items: Bin[] };

  const loading = ref(true);
  const own = ref<Row[]>([]);
  const shelves = ref<Shelf[]>([]);

  // The order is a custom field, which a list of entities does not carry, so each entity is read for it.
  async function rowOf(id: string, name: string): Promise<Row> {
    const { data } = await api.items.getLocation(id);
    return { id, name, order: data ? orderOf(data) : 0 };
  }

  // What is stored in a location, or, for a bin, what is inside that item: an item can be in a bin and have a location
  // of its own, which the location filter would miss.
  async function rowsIn(id: string, by: "location" | "item" = "location"): Promise<Row[]> {
    const { data } = await api.items.getAll(by === "item" ? { parentItemIds: [id] } : { parentIds: [id] });
    return sortByOrder(await Promise.all((data?.items ?? []).map(i => rowOf(i.id, i.name))));
  }

  // Counts loads, so one that finishes after another rack was picked is dropped instead of replacing its shelves.
  let loads = 0;

  // The rack's own items, then each shelf inside it with what is on that shelf.
  async function load() {
    const mine = ++loads;
    const id = props.rackId;
    loading.value = true;
    const { data: rack } = await api.items.getLocation(id);
    const direct = await rowsIn(id);
    const found = await Promise.all(
      (rack?.children ?? []).map(async c => ({
        ...(await rowOf(c.id, c.name)),
        items: await Promise.all(
          (await rowsIn(c.id)).map(async bin => ({ ...bin, contents: await rowsIn(bin.id, "item") }))
        ),
      }))
    );
    if (mine !== loads) {
      return;
    }
    own.value = direct;
    shelves.value = sortByOrder(found);
    loading.value = false;
  }

  watch(() => props.rackId, load, { immediate: true });

  // True while an order is being written. A second move would be compared with ranks the first has not stored yet, so
  // the buttons and drops wait until the write settles.
  const writing = ref(false);

  // Order is saved as it is changed: each sibling not already in its place gets its place written to its order field.
  // The list stays as the person left it; only a failure reloads what the server has.
  async function save(rows: Row[]) {
    writing.value = true;
    try {
      let ok = false;
      try {
        ok = await write(rows);
      } catch {
        // A request that was rejected, not answered: what the server stored is unknown.
      }
      if (!ok) {
        // The ranks the rows hold are no longer known to match the server, so read them again before another move.
        toast.error(t("layout.toast.order_failed"));
        await load().catch(() => undefined);
      }
    } finally {
      writing.value = false;
    }
  }

  // Writes the rows' order; false when a write failed.
  async function write(rows: Row[]): Promise<boolean> {
    const stored = Object.fromEntries(rows.map(r => [r.id, r.order]));
    let failed = false;
    for (const { id, order } of orderChanges(
      rows.map(r => r.id),
      stored
    )) {
      const { data: e } = await api.items.getLocation(id);
      if (!e) {
        failed = true;
        break;
      }
      const payload: EntityUpdate = {
        ...e,
        parentId: e.parent?.id ?? null,
        tagIds: e.tags?.map(tag => tag.id) ?? [],
        purchasePrice: e.purchasePrice || 0,
        soldPrice: e.soldPrice || 0,
        entityTypeId: e.entityType?.id,
        fields: withOrderField(e.fields ?? ([] as EntityFieldData[]), order),
      };
      const { error } = await api.items.updateLocation(id, payload);
      if (error) {
        failed = true;
        break;
      }
    }
    if (failed) {
      return false;
    }
    // What was written is now each row's order, so the next move compares against it.
    rows.forEach((r, i) => {
      r.order = i;
    });
    return true;
  }

  async function moveShelf(id: string, delta: -1 | 1) {
    if (writing.value) {
      return;
    }
    const ids = moveBy(
      shelves.value.map(s => s.id),
      id,
      delta
    );
    const rows = ids.map(i => shelves.value.find(s => s.id === i)!);
    shelves.value = rows;
    await save(rows);
  }

  // Dragging a bin onto another on the same shelf, or an item onto another in the same bin, puts it in that place.
  const dragging = ref<{ parent: string; id: string } | null>(null);
  // Firefox starts no drag without some data on it.
  function startDrag(e: DragEvent, parent: string, id: string) {
    e.dataTransfer?.setData("text/plain", id);
    if (e.dataTransfer) {
      e.dataTransfer.effectAllowed = "move";
    }
    dragging.value = { parent, id };
  }
  function dropped<T extends { id: string }>(list: T[], parent: string, targetId: string): T[] | null {
    const d = dragging.value;
    dragging.value = null;
    if (writing.value || !d || d.parent !== parent || d.id === targetId) {
      return null;
    }
    const moved = moveTo(
      list,
      list.findIndex(i => i.id === d.id),
      list.findIndex(i => i.id === targetId)
    );
    return moved === list ? null : moved;
  }
  async function dropBin(shelf: Shelf, targetId: string) {
    const moved = dropped(shelf.items, shelf.id, targetId);
    if (moved) {
      shelf.items = moved;
      await save(moved);
    }
  }
  async function dropItem(bin: Bin, targetId: string) {
    const moved = dropped(bin.contents, bin.id, targetId);
    if (moved) {
      bin.contents = moved;
      await save(moved);
    }
  }

  // The same for a bin by buttons, one place left or right.
  async function moveBin(shelf: Shelf, id: string, delta: -1 | 1) {
    if (writing.value) {
      return;
    }
    const ids = moveBy(
      shelf.items.map(i => i.id),
      id,
      delta
    );
    shelf.items = ids.map(i => shelf.items.find(b => b.id === i)!);
    await save(shelf.items);
  }
</script>

<template>
  <section class="flex flex-col gap-3 rounded-md border bg-card p-4" data-layout-panel>
    <header class="flex items-center justify-between gap-2">
      <h2 class="text-lg font-semibold">{{ rackName }}</h2>
      <div class="flex items-center gap-2">
        <Button as-child size="sm" data-layout-panel-open>
          <NuxtLink :to="`/location/${rackId}`">{{ t("layout.panel.open_rack") }}</NuxtLink>
        </Button>
        <Button variant="outline" size="sm" data-layout-panel-close @click="emit('close')">
          {{ t("global.close") }}
        </Button>
      </div>
    </header>

    <p v-if="loading" class="text-sm text-muted-foreground">{{ t("layout.panel.loading") }}</p>
    <template v-else>
      <p v-if="own.length === 0 && shelves.length === 0" class="text-sm text-muted-foreground">
        {{ t("layout.panel.empty") }}
      </p>

      <div v-if="own.length > 0" class="flex flex-col gap-1">
        <h3 class="text-sm font-medium">{{ t("layout.panel.on_rack") }}</h3>
        <ul class="flex flex-wrap gap-2">
          <li v-for="i in own" :key="i.id">
            <NuxtLink :to="`/item/${i.id}`" class="rounded-md border px-2 py-1 text-sm hover:bg-muted">
              {{ i.name }}
            </NuxtLink>
          </li>
        </ul>
      </div>

      <div v-for="(s, n) in shelves" :key="s.id" class="flex flex-col gap-1" data-layout-shelf>
        <h3 class="flex items-center gap-1 text-sm font-medium">
          <NuxtLink :to="`/location/${s.id}`" class="hover:underline">{{ s.name }}</NuxtLink>
          <Button
            variant="ghost"
            size="icon"
            class="size-6"
            :disabled="writing || n === 0"
            :title="t('layout.panel.shelf_up')"
            data-layout-shelf-up
            @click="moveShelf(s.id, -1)"
          >
            <MdiChevronUp />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            class="size-6"
            :disabled="writing || n === shelves.length - 1"
            :title="t('layout.panel.shelf_down')"
            data-layout-shelf-down
            @click="moveShelf(s.id, 1)"
          >
            <MdiChevronDown />
          </Button>
        </h3>
        <p v-if="s.items.length === 0" class="text-sm text-muted-foreground">{{ t("layout.panel.shelf_empty") }}</p>
        <ul v-else class="flex flex-wrap items-start gap-2">
          <li
            v-for="(bin, bi) in s.items"
            :key="bin.id"
            draggable="true"
            class="flex min-w-32 flex-col gap-1 rounded-md border bg-background p-2"
            :title="t('layout.panel.drag_to_order')"
            data-layout-bin
            @dragstart="startDrag($event, s.id, bin.id)"
            @dragover.prevent
            @drop.prevent.stop="dropBin(s, bin.id)"
            @dragend="dragging = null"
          >
            <div class="flex items-center gap-1">
              <NuxtLink :to="`/item/${bin.id}`" draggable="false" class="flex-1 text-sm font-medium hover:underline">
                {{ bin.name }}
              </NuxtLink>
              <Button
                variant="ghost"
                size="icon"
                class="size-6"
                :disabled="writing || bi === 0"
                :title="t('layout.panel.bin_left')"
                data-layout-bin-left
                @click="moveBin(s, bin.id, -1)"
              >
                <MdiChevronLeft />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                class="size-6"
                :disabled="writing || bi === s.items.length - 1"
                :title="t('layout.panel.bin_right')"
                data-layout-bin-right
                @click="moveBin(s, bin.id, 1)"
              >
                <MdiChevronRight />
              </Button>
            </div>
            <p v-if="bin.contents.length === 0" class="text-xs text-muted-foreground">
              {{ t("layout.panel.bin_empty") }}
            </p>
            <ul v-else class="flex flex-col gap-0.5">
              <li
                v-for="item in bin.contents"
                :key="item.id"
                draggable="true"
                data-layout-bin-item
                @dragstart.stop="startDrag($event, bin.id, item.id)"
                @dragover.prevent
                @drop.prevent.stop="dropItem(bin, item.id)"
                @dragend="dragging = null"
              >
                <NuxtLink :to="`/item/${item.id}`" draggable="false" class="text-xs hover:underline">{{
                  item.name
                }}</NuxtLink>
              </li>
            </ul>
          </li>
        </ul>
      </div>
    </template>
  </section>
</template>
