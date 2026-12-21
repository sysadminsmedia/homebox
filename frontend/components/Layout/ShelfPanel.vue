<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "@/components/ui/button";
  import { toast } from "@/components/ui/sonner";
  import MdiChevronUp from "~icons/mdi/chevron-up";
  import MdiChevronDown from "~icons/mdi/chevron-down";
  import MdiChevronLeft from "~icons/mdi/chevron-left";
  import MdiChevronRight from "~icons/mdi/chevron-right";
  import { moveBy, moveTo } from "~~/lib/layouts/order";
  import type { EntitySummary } from "~~/lib/api/types/data-contracts";

  const props = defineProps<{ rackId: string; rackName: string }>();
  const emit = defineEmits<{ close: [] }>();

  const { t } = useI18n();
  const api = useUserApi();

  // A bin on a shelf, with what is in it.
  type Bin = EntitySummary & { contents: EntitySummary[] };
  type Shelf = { id: string; name: string; items: Bin[] };

  const loading = ref(true);
  const own = ref<EntitySummary[]>([]);
  const shelves = ref<Shelf[]>([]);

  async function itemsIn(id: string): Promise<EntitySummary[]> {
    const { data } = await api.items.getAll({ parentIds: [id], orderBy: "layoutOrder" });
    // parentIds is where things are stored; only direct children can be put in order, so a thing stored here but
    // contained in another is left out.
    return (data?.items ?? []).filter(i => i.parent?.id === id);
  }

  // The rack's own items, then each shelf inside it with what is on that shelf.
  async function load() {
    loading.value = true;
    const { data: rack } = await api.items.getLocation(props.rackId);
    own.value = await itemsIn(props.rackId);
    shelves.value = await Promise.all(
      (rack?.children ?? []).map(async c => ({
        id: c.id,
        name: c.name,
        items: await Promise.all((await itemsIn(c.id)).map(async bin => ({ ...bin, contents: await itemsIn(bin.id) }))),
      }))
    );
    loading.value = false;
  }

  watch(() => props.rackId, load, { immediate: true });

  // Order is saved as it is changed: the parent's children in the order shown. A failure puts back what the server has.
  async function save(parentId: string, ids: string[]) {
    const { error } = await api.layouts.setOrder(parentId, ids);
    if (error) {
      toast.error(t("layout.toast.order_failed"));
      await load();
    }
  }

  async function moveShelf(id: string, delta: -1 | 1) {
    const ids = moveBy(
      shelves.value.map(s => s.id),
      id,
      delta
    );
    shelves.value = ids.map(i => shelves.value.find(s => s.id === i)!);
    await save(props.rackId, ids);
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
    if (!d || d.parent !== parent || d.id === targetId) {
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
      await save(
        shelf.id,
        moved.map(i => i.id)
      );
    }
  }
  async function dropItem(bin: Bin, targetId: string) {
    const moved = dropped(bin.contents, bin.id, targetId);
    if (moved) {
      bin.contents = moved;
      await save(
        bin.id,
        moved.map(i => i.id)
      );
    }
  }

  // The same for a bin by buttons, one place left or right.
  async function moveBin(shelf: Shelf, id: string, delta: -1 | 1) {
    const ids = moveBy(
      shelf.items.map(i => i.id),
      id,
      delta
    );
    shelf.items = ids.map(i => shelf.items.find(b => b.id === i)!);
    await save(shelf.id, ids);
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
            :disabled="n === 0"
            :title="t('layout.panel.shelf_up')"
            :aria-label="t('layout.panel.shelf_up')"
            data-layout-shelf-up
            @click="moveShelf(s.id, -1)"
          >
            <MdiChevronUp />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            class="size-6"
            :disabled="n === shelves.length - 1"
            :title="t('layout.panel.shelf_down')"
            :aria-label="t('layout.panel.shelf_down')"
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
                :disabled="bi === 0"
                :title="t('layout.panel.bin_left')"
                :aria-label="t('layout.panel.bin_left')"
                data-layout-bin-left
                @click="moveBin(s, bin.id, -1)"
              >
                <MdiChevronLeft />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                class="size-6"
                :disabled="bi === s.items.length - 1"
                :title="t('layout.panel.bin_right')"
                :aria-label="t('layout.panel.bin_right')"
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
