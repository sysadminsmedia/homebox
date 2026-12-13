<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import { Button } from "@/components/ui/button";
  import { toast } from "@/components/ui/sonner";
  import DragGrip from "@/components/Layout/DragGrip.vue";
  import { layoutRackOf } from "~~/lib/map/focus";
  import ShelfPanel from "@/components/Layout/ShelfPanel.vue";
  import DrawingLayer from "@/components/Layout/DrawingLayer.vue";
  import DrawingPanel from "@/components/Layout/DrawingPanel.vue";
  import type { EntityFieldData, EntityUpdate, TreeItem } from "~~/lib/api/types/data-contracts";
  import {
    changedRacks,
    clampMapSize,
    moveRack,
    newRack,
    rackReach,
    removedRacks,
    resizeRack,
    turnRack,
    turnRackByPointer,
    unplacedChildren,
    withBoxFields,
    withoutBoxFields,
    withSizeFields,
    type Choice,
  } from "~~/lib/map/mapEdit";
  import { mapSizeOf, turnTransform } from "~~/lib/map/mapFields";
  import { planOf, type MapPlan, type MapRack } from "~~/lib/map/mapPlan";

  const { t } = useI18n();

  definePageMeta({
    middleware: ["auth"],
  });

  useHead({
    title: "HomeBox | " + t("layout.title"),
  });

  const api = useUserApi();
  const route = useRoute();
  const router = useRouter();

  type LayoutChoice = { id: string; name: string };

  // A layout is a top-level location with a size, so read each top-level location once.
  // A failed request is an error to show with a retry, not data to use.
  const { data: layouts, error: listError } = useAsyncData("layouts", async (): Promise<LayoutChoice[]> => {
    const { data: tree, error: treeError } = await api.items.getTree({ withItems: false });
    if (treeError || !Array.isArray(tree)) {
      throw new Error("layouts");
    }
    const found: LayoutChoice[] = [];
    for (const node of tree) {
      const { data, error } = await api.items.getLocation(node.id);
      if (error || !data) {
        throw new Error("layouts");
      }
      if (mapSizeOf(data)) {
        found.push({ id: node.id, name: node.name });
      }
    }
    return found;
  });

  const chosen = computed(() => {
    const wanted = route.query.layout;
    return (layouts.value ?? []).find(m => m.id === wanted)?.id ?? layouts.value?.[0]?.id ?? null;
  });

  const { data: plan, error: planError } = useAsyncData(
    "layout-plan",
    async (): Promise<MapPlan | null> => {
      if (!chosen.value) {
        return null;
      }
      const { data: layout, error } = await api.items.getLocation(chosen.value);
      if (error || !layout) {
        throw new Error("layout");
      }
      const racks = [];
      for (const child of layout.children ?? []) {
        const { data, error: rackError } = await api.items.getLocation(child.id);
        if (rackError || !data) {
          throw new Error("layout");
        }
        racks.push(data);
      }
      return planOf(layout, racks);
    },
    { watch: [chosen] }
  );
  // The loaded layout is the one selected; right after a switch it is still the previous one.
  const ready = computed(() => !!plan.value && plan.value.id === chosen.value);
  const loadFailed = computed(() => !!listError.value || !!planError.value);
  function retryLoad() {
    return Promise.all([refreshNuxtData("layouts"), refreshNuxtData("layout-plan")]);
  }

  // Drawing the floor plan: shapes added, moved, resized and turned in their own editor. It is saved as an svg to
  // edit again and a png that is the picture under the racks.
  const fp = useFloorplan(
    plan,
    async () => {
      await refreshNuxtData("layout-plan");
    },
    size => (plan.value ? writeFields(plan.value.id, f => withSizeFields(f, size)) : Promise.resolve(false))
  );
  const drawing = computed(() => fp.active.value);

  function backdropUrl(p: MapPlan): string | null {
    return p.backdrop ? api.authURL(`/entities/${p.id}/attachments/${p.backdrop}`) : null;
  }

  function pick(id: string) {
    // Switching clears the draft, which a save in progress is still reading.
    if (saving.value || fp.saving.value) {
      return;
    }
    panelRack.value = null;
    leaveEditing();
    fp.cancel();
    router.replace({ query: { layout: id } });
  }

  // Editing works on a copy of the racks; Save writes the layout_* fields of the racks that moved.
  const editing = ref(false);
  const draft = ref<MapRack[]>([]);
  const saving = ref(false);
  // The layout the draft was made from; Save only writes to that one.
  let draftFor = "";
  const svg = ref<SVGSVGElement | null>(null);
  const selected = ref<string | null>(null);
  const sizeDraft = ref({ width: 0, height: 0 });
  const addable = ref<Choice[]>([]);
  let treeCache: TreeItem[] = [];
  let drag: {
    id: string;
    last: { x: number; y: number };
    mode: "move" | "resize" | "turn";
    from: MapRack;
    pressed: { x: number; y: number };
  } | null = null;

  // While editing, the size being typed in is the size drawn.
  const dims = computed(() => {
    if (fp.drawing.value) {
      return { width: fp.drawing.value.width, height: fp.drawing.value.height };
    }
    return editing.value ? sizeDraft.value : (plan.value?.size ?? sizeDraft.value);
  });
  const shown = computed(() => (editing.value ? draft.value : (plan.value?.racks ?? [])));
  const dirty = computed(() => {
    const p = plan.value;
    if (!p) {
      return false;
    }
    return (
      changedRacks(p.racks, draft.value).length > 0 ||
      removedRacks(p.racks, draft.value).length > 0 ||
      sizeDraft.value.width !== p.size.width ||
      sizeDraft.value.height !== p.size.height
    );
  });

  async function startEditing() {
    const p = plan.value;
    if (!p || !ready.value) {
      return;
    }
    draftFor = p.id;
    draft.value = p.racks.map(r => ({ ...r, box: { ...r.box } }));
    sizeDraft.value = { ...p.size };
    editing.value = true;
    const { data: tree } = await api.items.getTree({ withItems: false });
    treeCache = tree ?? [];
    refreshAddable();
  }

  function refreshAddable() {
    addable.value = unplacedChildren(
      treeCache,
      plan.value?.id ?? "",
      draft.value.map(r => r.id)
    );
  }

  // While Save is writing, the draft is left alone: an edit now would be cleared when editing ends.
  function addRack(id: string) {
    if (saving.value) {
      return;
    }
    const c = addable.value.find(a => a.id === id);
    if (!c) {
      return;
    }
    draft.value.push(newRack(c, sizeDraft.value));
    selected.value = c.id;
    refreshAddable();
  }

  function removePicked() {
    if (saving.value) {
      return;
    }
    draft.value = draft.value.filter(r => r.id !== selected.value);
    selected.value = null;
    refreshAddable();
  }

  function setSize(key: "width" | "height", value: number) {
    if (!saving.value && Number.isFinite(value)) {
      // Not under a rack in the draft: a rack outside the layout could not be dragged back.
      sizeDraft.value[key] = clampMapSize(value, rackReach(draft.value)[key]);
    }
  }

  function leaveEditing() {
    editing.value = false;
    draft.value = [];
    selected.value = null;
    drag = null;
  }

  // Pointer position in map units, whatever the size the svg is drawn at.
  function unitsAt(e: PointerEvent): { x: number; y: number } | null {
    const el = svg.value;
    const m = el?.getScreenCTM();
    if (!el || !m) {
      return null;
    }
    const pt = new DOMPoint(e.clientX, e.clientY).matrixTransform(m.inverse());
    return { x: pt.x, y: pt.y };
  }

  // The grip is drawn at a steady size on screen, whatever the map size.
  // The grips are about 22 pixels on screen, big enough to grab on a phone, whatever the layout size.
  const perPixel = ref(1);
  function measure() {
    const w = svg.value?.getBoundingClientRect().width;
    if (w) {
      perPixel.value = dims.value.width / w;
    }
  }
  onMounted(() => window.addEventListener("resize", measure));
  onBeforeUnmount(() => window.removeEventListener("resize", measure));
  watch([svg, () => dims.value.width, editing], measure, { flush: "post" });
  const handleSize = computed(() => Math.max(8, Math.round(22 * perPixel.value)));

  // Arriving from "Show on layout": the rack holding the entity in ?focus= is highlighted and its panel opens.
  const { data: focusRack } = useAsyncData(
    "layout-focus",
    async (): Promise<string | null> => {
      const wanted = route.query.focus;
      if (typeof wanted !== "string" || !plan.value) {
        return null;
      }
      const path = await api.items.fullpath(wanted);
      const top = layoutRackOf(path.data?.map(p => p.id) ?? []);
      return top && top.layoutId === plan.value.id && plan.value.racks.some(r => r.id === top.rackId)
        ? top.rackId
        : null;
    },
    { watch: [() => route.query.focus, plan] }
  );
  watch(focusRack, id => {
    if (id) {
      panelRack.value = id;
    }
  });

  // Clicking a rack when not editing opens its shelves below the plan.
  const panelRack = ref<string | null>(null);
  const panelName = computed(() => plan.value?.racks.find(r => r.id === panelRack.value)?.name ?? "");
  const picked = computed(() => draft.value.find(r => r.id === selected.value) ?? null);

  function dragStart(e: PointerEvent, id: string, mode: "move" | "resize" | "turn" = "move") {
    const at = unitsAt(e);
    if (!editing.value || saving.value || !at) {
      return;
    }
    e.stopPropagation();
    selected.value = id;
    const from = draft.value.find(r => r.id === id);
    if (!from) {
      return;
    }
    drag = { id, last: at, mode, from: { ...from, box: { ...from.box } }, pressed: at };
    (e.currentTarget as Element).setPointerCapture(e.pointerId);
  }

  function dragMove(e: PointerEvent) {
    const at = unitsAt(e);
    if (!drag || !at) {
      return;
    }
    const { id } = drag;
    const i = draft.value.findIndex(r => r.id === id);
    if (i < 0) {
      return;
    }
    if (drag.mode === "turn") {
      draft.value[i] = turnRackByPointer(drag.from, drag.pressed, at, e.shiftKey);
    } else {
      const change = drag.mode === "resize" ? resizeRack : moveRack;
      // From where the drag began, so slow movement is not lost to rounding at each step.
      draft.value[i] = change(drag.from, at.x - drag.pressed.x, at.y - drag.pressed.y, sizeDraft.value);
    }
  }

  function dragEnd() {
    drag = null;
  }

  // Turn the picked rack: an angle typed in, or a step of 90 degrees.
  function turnPicked(deg: number, by = false) {
    const i = draft.value.findIndex(r => r.id === selected.value);
    if (!saving.value && i >= 0 && Number.isFinite(deg)) {
      draft.value[i] = turnRack(draft.value[i]!, deg, by);
    }
  }

  // Read a location, change its fields and write it back; true when it worked.
  async function writeFields(id: string, change: (fields: EntityFieldData[]) => EntityFieldData[]): Promise<boolean> {
    const { data: e, error: loadError } = await api.items.getLocation(id);
    if (loadError || !e) {
      return false;
    }
    const payload: EntityUpdate = {
      ...e,
      parentId: e.parent?.id ?? null,
      tagIds: e.tags?.map(t => t.id) ?? [],
      purchasePrice: e.purchasePrice || 0,
      soldPrice: e.soldPrice || 0,
      entityTypeId: e.entityType?.id,
      fields: change(e.fields ?? []),
    };
    const { error } = await api.items.updateLocation(id, payload);
    return !error;
  }

  async function startDrawing() {
    panelRack.value = null;
    if (!(await fp.begin())) {
      toast.error(t("layout.toast.draw_failed"));
    }
  }

  async function saveDrawing() {
    if (await fp.save()) {
      toast.success(t("layout.toast.saved"));
      if (fp.cleanup.value) {
        toast.error(t("layout.toast.cleanup_failed"));
      }
    } else {
      toast.error(t("layout.toast.save_failed"));
    }
  }

  async function save() {
    const p = plan.value;
    if (!p || p.id !== draftFor) {
      return;
    }
    saving.value = true;
    let ok = true;
    try {
      for (const rack of changedRacks(p.racks, draft.value)) {
        ok = ok && (await writeFields(rack.id, f => withBoxFields(f, rack.box)));
      }
      for (const id of removedRacks(p.racks, draft.value)) {
        ok = ok && (await writeFields(id, withoutBoxFields));
      }
      if (ok && (sizeDraft.value.width !== p.size.width || sizeDraft.value.height !== p.size.height)) {
        ok = await writeFields(p.id, f => withSizeFields(f, sizeDraft.value));
      }
    } catch {
      // A lost connection: keep the draft so the edits are not lost.
      ok = false;
    } finally {
      saving.value = false;
    }
    if (!ok) {
      // Some racks may have been written: compare the next try with what the server has now.
      await refreshNuxtData("layout-plan").catch(() => undefined);
      toast.error(t("layout.toast.save_failed"));
      return;
    }
    toast.success(t("layout.toast.saved"));
    leaveEditing();
    await refreshNuxtData("layout-plan");
  }
</script>

<template>
  <BaseContainer class="flex flex-col gap-4">
    <BaseSectionHeader>{{ $t("layout.title") }}</BaseSectionHeader>

    <p v-if="layouts && layouts.length === 0" class="text-muted-foreground" data-layout-none>
      {{ $t("layout.none") }}
    </p>

    <label v-if="layouts && layouts.length > 1" class="flex items-center gap-2 text-sm">
      {{ $t("layout.switch") }}
      <select
        class="rounded-md border bg-background px-3 py-1"
        :value="chosen"
        :disabled="saving || fp.saving.value"
        data-layout-select
        @change="pick(($event.target as HTMLSelectElement).value)"
      >
        <option v-for="m in layouts" :key="m.id" :value="m.id">{{ m.name }}</option>
      </select>
    </label>

    <div v-if="loadFailed" class="flex items-center gap-2 text-sm" data-layout-load-failed>
      <span class="text-destructive">{{ $t("layout.load_failed") }}</span>
      <Button variant="outline" size="sm" @click="retryLoad">{{ $t("layout.retry") }}</Button>
    </div>

    <div v-if="plan" class="flex items-center gap-2">
      <template v-if="!editing && !drawing">
        <Button variant="outline" size="sm" :disabled="!ready" data-layout-edit @click="startEditing">
          {{ $t("global.edit") }}
        </Button>
        <Button variant="outline" size="sm" :disabled="!ready" data-layout-draw @click="startDrawing">
          {{ $t("layout.draw") }}
        </Button>
        <Button variant="outline" size="sm" as-child data-layout-open-location>
          <NuxtLink :to="`/location/${plan.id}`">{{ $t("layout.open_location") }}</NuxtLink>
        </Button>
      </template>
      <template v-else-if="drawing">
        <Button size="sm" :disabled="!fp.dirty.value || fp.saving.value" data-layout-draw-save @click="saveDrawing">
          {{ $t("layout.draw_save") }}
        </Button>
        <Button variant="outline" size="sm" :disabled="!fp.canUndo.value" data-layout-draw-undo @click="fp.undo()">
          {{ $t("layout.undo") }}
        </Button>
        <Button variant="outline" size="sm" :disabled="fp.saving.value" data-layout-draw-cancel @click="fp.cancel()">
          {{ $t("global.cancel") }}
        </Button>
        <span class="text-sm text-muted-foreground">{{ $t("layout.draw_hint") }}</span>
      </template>
      <template v-else>
        <Button size="sm" :disabled="!dirty || saving" data-layout-save @click="save">
          {{ $t("layout.save") }}
        </Button>
        <Button variant="outline" size="sm" :disabled="saving" data-layout-cancel @click="leaveEditing">
          {{ $t("global.cancel") }}
        </Button>
        <label class="flex items-center gap-1 text-sm">
          {{ $t("layout.width") }}
          <input
            type="number"
            class="w-20 rounded-md border bg-background px-2 py-1"
            :value="sizeDraft.width"
            data-layout-width
            @change="setSize('width', Number(($event.target as HTMLInputElement).value))"
          />
        </label>
        <label class="flex items-center gap-1 text-sm">
          {{ $t("layout.height") }}
          <input
            type="number"
            class="w-20 rounded-md border bg-background px-2 py-1"
            :value="sizeDraft.height"
            data-layout-height
            @change="setSize('height', Number(($event.target as HTMLInputElement).value))"
          />
        </label>
        <select
          v-if="addable.length > 0"
          class="rounded-md border bg-background px-2 py-1 text-sm"
          data-layout-add
          @change="
            addRack(($event.target as HTMLSelectElement).value);
            ($event.target as HTMLSelectElement).value = '';
          "
        >
          <option value="">{{ $t("layout.add") }}</option>
          <option v-for="a in addable" :key="a.id" :value="a.id">{{ a.name }}</option>
        </select>
        <template v-if="picked">
          <label class="flex items-center gap-1 text-sm">
            {{ $t("layout.turn") }}
            <input
              type="number"
              min="-179"
              max="180"
              class="w-20 rounded-md border bg-background px-2 py-1"
              :value="picked.box.rotate"
              data-layout-turn
              @change="turnPicked(Number(($event.target as HTMLInputElement).value))"
            />
          </label>
          <Button variant="outline" size="sm" data-layout-turn-step @click="turnPicked(90, true)">
            {{ $t("layout.turn_step") }}
          </Button>
          <Button variant="outline" size="sm" data-layout-remove @click="removePicked">
            {{ $t("layout.remove") }}
          </Button>
        </template>
        <span v-else class="text-sm text-muted-foreground">{{ $t("layout.drag_hint") }}</span>
      </template>
    </div>

    <div v-if="plan" class="flex flex-col gap-3 lg:flex-row">
      <svg
        ref="svg"
        :viewBox="`0 0 ${dims.width} ${dims.height}`"
        class="w-full rounded-md border bg-muted"
        role="img"
        :aria-label="plan.name"
        data-layout-plan
      >
        <image
          v-if="backdropUrl(plan) && !drawing"
          :href="backdropUrl(plan)!"
          x="0"
          y="0"
          :width="dims.width"
          :height="dims.height"
          preserveAspectRatio="none"
        />
        <g v-for="r in shown" :key="r.id" :class="drawing ? 'pointer-events-none' : ''" :data-layout-rack="r.id">
          <g
            :transform="turnTransform(r.box)"
            :class="editing ? 'cursor-move touch-none' : 'cursor-pointer'"
            @click="!editing && !drawing && (panelRack = r.id)"
            @pointerdown="dragStart($event, r.id)"
            @pointermove="dragMove"
            @pointerup="dragEnd"
            @pointercancel="dragEnd"
          >
            <rect
              v-if="focusRack === r.id"
              :x="r.box.x - 6"
              :y="r.box.y - 6"
              :width="r.box.w + 12"
              :height="r.box.h + 12"
              class="animate-pulse fill-primary/30 stroke-primary"
              stroke-width="4"
              vector-effect="non-scaling-stroke"
              data-layout-focus
            />
            <rect
              :x="r.box.x"
              :y="r.box.y"
              :width="r.box.w"
              :height="r.box.h"
              class="fill-primary/20 stroke-primary"
              stroke-width="2"
              vector-effect="non-scaling-stroke"
            />
            <text
              :x="r.box.x + r.box.w / 2"
              :y="r.box.y + r.box.h / 2"
              text-anchor="middle"
              dominant-baseline="central"
              class="fill-foreground"
              :font-size="Math.max(8, Math.min(r.box.w, r.box.h) / 3)"
            >
              {{ r.name }}
            </text>
            <g v-if="editing && selected === r.id">
              <DragGrip
                kind="resize"
                data-layout-handle
                :cx="r.box.x + r.box.w"
                :cy="r.box.y + r.box.h"
                :size="handleSize"
                @pointerdown="dragStart($event, r.id, 'resize')"
              />
              <DragGrip
                kind="turn"
                data-layout-turn-handle
                :cx="r.box.x + r.box.w + handleSize * 0.8"
                :cy="r.box.y - handleSize * 0.8"
                :size="handleSize"
                @pointerdown="dragStart($event, r.id, 'turn')"
              />
              <DragGrip
                kind="trash"
                data-layout-trash
                :cx="r.box.x - handleSize * 0.8"
                :cy="r.box.y - handleSize * 0.8"
                :size="handleSize"
                @pointerdown.stop
                @click="removePicked"
              />
            </g>
          </g>
        </g>
        <DrawingLayer
          v-if="fp.drawing.value"
          :drawing="fp.drawing.value"
          :picked="fp.picked.value"
          :grip="handleSize"
          @pick="fp.pick($event)"
          @change="(id, patch, step) => fp.change(id, patch, step)"
          @remove="fp.remove($event)"
        />
      </svg>
      <DrawingPanel
        v-if="fp.drawing.value"
        :shape="fp.shape.value"
        :width="fp.drawing.value.width"
        :height="fp.drawing.value.height"
        @add="fp.add($event)"
        @furniture="fp.addFurniture($event)"
        @corner="fp.picked.value && fp.corner(fp.picked.value, $event)"
        @picture="fp.addPicture($event)"
        @size="(w, h) => fp.resize(w, h)"
        @change="(patch, step) => fp.picked.value && fp.change(fp.picked.value, patch, step)"
        @reorder="fp.picked.value && fp.reorder(fp.picked.value, $event)"
        @remove="fp.picked.value && fp.remove(fp.picked.value)"
      />
    </div>

    <ShelfPanel
      v-if="panelRack && !editing && !drawing"
      :rack-id="panelRack"
      :rack-name="panelName"
      @close="panelRack = null"
    />
  </BaseContainer>
</template>
