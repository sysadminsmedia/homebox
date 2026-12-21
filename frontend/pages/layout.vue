<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import type { LayoutOut, LayoutPlacement, TreeItem } from "~~/lib/api/types/data-contracts";
  import { Button } from "@/components/ui/button";
  import { toast } from "@/components/ui/sonner";
  import DragGrip from "@/components/Layout/DragGrip.vue";
  import { rackFor } from "~~/lib/layouts/focus";
  import ShelfPanel from "@/components/Layout/ShelfPanel.vue";
  import DrawingLayer from "@/components/Layout/DrawingLayer.vue";
  import DrawingPanel from "@/components/Layout/DrawingPanel.vue";
  import {
    changedPlacements,
    clampLayoutSize,
    moveBox,
    newPlacement,
    removedIds,
    resizeBox,
    turnBox,
    turnByPointer,
    unplacedBelow,
    type Choice,
  } from "~~/lib/layouts/editor";
  import { labelSize, turnTransform } from "~~/lib/layouts/geometry";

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

  // A failed request is an error to show with a retry, not data to use.
  const { data: layouts, error: listError } = useAsyncData("layouts", async () => {
    const { data, error } = await api.layouts.getAll();
    if (error || !Array.isArray(data)) {
      throw new Error("layouts");
    }
    return data;
  });

  const chosen = computed(() => {
    const wanted = route.query.layout;
    return (layouts.value ?? []).find(m => m.id === wanted)?.id ?? layouts.value?.[0]?.id ?? null;
  });

  const { data: layout, error: layoutError } = useAsyncData(
    "layout",
    async (): Promise<LayoutOut | null> => {
      if (!chosen.value) {
        return null;
      }
      const { data, error } = await api.layouts.get(chosen.value);
      if (error || !data || !Array.isArray(data.placements)) {
        throw new Error("layout");
      }
      return data;
    },
    { watch: [chosen] }
  );
  // The loaded layout is the one selected; right after a switch it is still the previous one.
  const ready = computed(() => !!layout.value && layout.value.id === chosen.value);
  const loadFailed = computed(() => !!listError.value || !!layoutError.value);
  function retryLoad() {
    return Promise.all([refreshNuxtData("layouts"), refreshNuxtData("layout")]);
  }

  // Drawing the floor plan: shapes added, moved, resized and turned in their own editor, saved as an SVG file.
  const fp = useFloorplan(layout, async () => {
    await refreshNuxtData("layout");
  });
  const drawing = computed(() => fp.active.value);

  // The floor plan is an attachment of the layout's location.
  function planUrl(m: LayoutOut): string | null {
    return m.drawingId ? api.authURL(`/entities/${m.id}/attachments/${m.drawingId}`) : null;
  }

  // A placement drawn as a picture shows an attachment of the placed entity.
  function pictureUrl(entityId: string, pictureId: string): string {
    return api.authURL(`/entities/${entityId}/attachments/${pictureId}`);
  }

  // Arriving from "Show on layout": the rack holding the entity in ?focus= is highlighted and its panel opens.
  const { data: focusRack } = useAsyncData(
    "layout-focus",
    async (): Promise<string | null> => {
      const wanted = route.query.focus;
      if (typeof wanted !== "string" || !layout.value) {
        return null;
      }
      const path = await api.items.fullpath(wanted);
      return rackFor(
        path.data?.map(p => p.id) ?? [],
        layout.value.placements.map(p => p.entityId)
      );
    },
    { watch: [() => route.query.focus, layout] }
  );
  watch(focusRack, id => {
    if (id) {
      panelRack.value = id;
    }
  });

  // Clicking a rack when not editing opens its shelves below the plan.
  const panelRack = ref<string | null>(null);
  const panelName = computed(() => layout.value?.placements.find(p => p.entityId === panelRack.value)?.name ?? "");

  // Opens a rack's shelves: from a click, or Enter or Space on the focused rack. Not while editing or drawing.
  function openRack(id: string) {
    if (!editing.value && !drawing.value) {
      panelRack.value = id;
    }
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

  // Editing works on a copy; Save sends only what moved.
  const editing = ref(false);
  const draft = ref<LayoutPlacement[]>([]);
  const saving = ref(false);
  // The layout the draft was made from; Save only writes to that one.
  let draftFor = "";
  const svg = ref<SVGSVGElement | null>(null);
  const selected = ref<string | null>(null);
  const sizeDraft = ref({ width: 0, height: 0 });
  const addable = ref<Choice[]>([]);
  let drag: {
    id: string;
    last: { x: number; y: number };
    mode: "move" | "resize" | "turn";
    from: LayoutPlacement;
    pressed: { x: number; y: number };
  } | null = null;

  // While editing, the size being typed in is the size drawn.
  const dims = computed(() => {
    if (fp.drawing.value) {
      return { width: fp.drawing.value.width, height: fp.drawing.value.height };
    }
    return editing.value ? sizeDraft.value : (layout.value ?? sizeDraft.value);
  });
  const shown = computed(() => (editing.value ? draft.value : (layout.value?.placements ?? [])));
  const dirty = computed(() => {
    const l = layout.value;
    if (!l) {
      return false;
    }
    return (
      changedPlacements(l.placements, draft.value).length > 0 ||
      removedIds(l.placements, draft.value).length > 0 ||
      sizeDraft.value.width !== l.width ||
      sizeDraft.value.height !== l.height
    );
  });

  async function startEditing() {
    const l = layout.value;
    if (!l || !ready.value) {
      return;
    }
    draftFor = l.id;
    draft.value = l.placements.map(p => ({ ...p }));
    sizeDraft.value = { width: l.width, height: l.height };
    editing.value = true;
    const { data: tree } = await api.items.getTree({ withItems: false });
    refreshAddable(tree ?? []);
    treeCache = tree ?? [];
  }

  let treeCache: TreeItem[] = [];

  function refreshAddable(tree: TreeItem[] = treeCache) {
    addable.value = unplacedBelow(
      tree,
      layout.value?.id ?? "",
      draft.value.map(p => p.entityId)
    );
  }

  // While Save is writing, the draft is left alone: an edit now would be cleared when editing ends.
  function addPlacement(id: string) {
    if (saving.value) {
      return;
    }
    const c = addable.value.find(a => a.id === id);
    if (!c) {
      return;
    }
    draft.value.push(newPlacement(c, sizeDraft.value));
    selected.value = c.id;
    refreshAddable();
  }

  function removePicked() {
    if (saving.value) {
      return;
    }
    draft.value = draft.value.filter(p => p.entityId !== selected.value);
    selected.value = null;
    refreshAddable();
  }

  function setSize(key: "width" | "height", value: number) {
    if (!saving.value && Number.isFinite(value)) {
      sizeDraft.value[key] = clampLayoutSize(value);
    }
  }

  function leaveEditing() {
    editing.value = false;
    draft.value = [];
    selected.value = null;
    drag = null;
  }

  // Pointer position in layout units, whatever the size the svg is drawn at.
  function unitsAt(e: PointerEvent): { x: number; y: number } | null {
    const el = svg.value;
    const m = el?.getScreenCTM();
    if (!el || !m) {
      return null;
    }
    const pt = new DOMPoint(e.clientX, e.clientY).matrixTransform(m.inverse());
    return { x: pt.x, y: pt.y };
  }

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
  const picked = computed(() => draft.value.find(p => p.entityId === selected.value) ?? null);

  function dragStart(e: PointerEvent, id: string, mode: "move" | "resize" | "turn" = "move") {
    const at = unitsAt(e);
    if (!editing.value || saving.value || !at) {
      return;
    }
    e.stopPropagation();
    selected.value = id;
    const from = draft.value.find(p => p.entityId === id);
    if (!from) {
      return;
    }
    drag = { id, last: at, mode, from: { ...from }, pressed: at };
    (e.currentTarget as Element).setPointerCapture(e.pointerId);
  }

  function dragMove(e: PointerEvent) {
    const at = unitsAt(e);
    if (!drag || !at) {
      return;
    }
    const { id } = drag;
    const i = draft.value.findIndex(p => p.entityId === id);
    if (i < 0) {
      return;
    }
    if (drag.mode === "turn") {
      draft.value[i] = turnByPointer(drag.from, drag.pressed, at, e.shiftKey);
    } else {
      const change = drag.mode === "resize" ? resizeBox : moveBox;
      // From where the drag began, so slow movement is not lost to rounding at each step.
      draft.value[i] = change(drag.from, at.x - drag.pressed.x, at.y - drag.pressed.y, sizeDraft.value);
    }
  }

  function dragEnd() {
    drag = null;
  }

  // Turn the picked placement: an angle typed in, or a step of 90 degrees.
  function turnPicked(deg: number, by = false) {
    const i = draft.value.findIndex(p => p.entityId === selected.value);
    if (!saving.value && i >= 0 && Number.isFinite(deg)) {
      draft.value[i] = turnBox(draft.value[i]!, deg, by);
    }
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
    const l = layout.value;
    if (!l || l.id !== draftFor) {
      return;
    }
    saving.value = true;
    let failed = false;
    try {
      const { error } = await api.layouts.saveLayout(l.id, {
        placements: changedPlacements(l.placements, draft.value),
        remove: removedIds(l.placements, draft.value),
        width: sizeDraft.value.width !== l.width ? sizeDraft.value.width : null,
        height: sizeDraft.value.height !== l.height ? sizeDraft.value.height : null,
      });
      failed = !!error;
    } catch {
      // A lost connection: keep the draft so the edits are not lost.
      failed = true;
    } finally {
      saving.value = false;
    }
    if (failed) {
      toast.error(t("layout.toast.save_failed"));
      return;
    }
    toast.success(t("layout.toast.saved"));
    leaveEditing();
    await refreshNuxtData("layout");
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

    <div v-if="layout" class="flex items-center gap-2">
      <template v-if="!editing && !drawing">
        <Button variant="outline" size="sm" :disabled="!ready" data-layout-edit @click="startEditing">
          {{ $t("global.edit") }}
        </Button>
        <Button variant="outline" size="sm" :disabled="!ready" data-layout-draw @click="startDrawing">
          {{ $t("layout.draw") }}
        </Button>
        <Button variant="outline" size="sm" as-child data-layout-open-location>
          <NuxtLink :to="`/location/${layout.id}`">{{ $t("layout.open_location") }}</NuxtLink>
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
            addPlacement(($event.target as HTMLSelectElement).value);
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
              :value="picked.rotate"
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

    <div v-if="layout" class="flex flex-col gap-4 lg:flex-row lg:items-start">
      <svg
        ref="svg"
        :viewBox="`0 0 ${dims.width} ${dims.height}`"
        class="w-full rounded-md border bg-muted"
        role="group"
        :aria-label="layout.name"
        data-layout-plan
      >
        <image
          v-if="planUrl(layout) && !drawing"
          :href="planUrl(layout)!"
          x="0"
          y="0"
          :width="dims.width"
          :height="dims.height"
          preserveAspectRatio="none"
        />
        <g
          v-for="p in shown"
          :key="p.entityId"
          :class="drawing ? 'pointer-events-none' : ''"
          :data-layout-rack="p.entityId"
        >
          <g
            :transform="turnTransform(p)"
            :class="
              editing
                ? 'cursor-move touch-none'
                : 'cursor-pointer rounded-sm focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary'
            "
            :role="editing || drawing ? undefined : 'button'"
            :tabindex="editing || drawing ? undefined : 0"
            :aria-label="editing || drawing ? undefined : p.name"
            @click="openRack(p.entityId)"
            @keydown.enter.prevent="openRack(p.entityId)"
            @keydown.space.prevent="openRack(p.entityId)"
            @pointerdown="dragStart($event, p.entityId)"
            @pointermove="dragMove"
            @pointerup="dragEnd"
            @pointercancel="dragEnd"
          >
            <image
              v-if="p.pictureId"
              :href="pictureUrl(p.entityId, p.pictureId)"
              :x="p.x"
              :y="p.y"
              :width="p.w"
              :height="p.h"
              preserveAspectRatio="none"
            />
            <rect
              v-if="focusRack === p.entityId"
              :x="p.x - 6"
              :y="p.y - 6"
              :width="p.w + 12"
              :height="p.h + 12"
              class="animate-pulse fill-primary/30 stroke-primary"
              stroke-width="4"
              vector-effect="non-scaling-stroke"
              data-layout-focus
            />
            <rect
              :x="p.x"
              :y="p.y"
              :width="p.w"
              :height="p.h"
              :class="[
                p.pictureId ? 'fill-transparent stroke-primary' : 'fill-primary/20 stroke-primary',
                editing && selected === p.entityId ? 'stroke-[3]' : '',
              ]"
              stroke-width="2"
              vector-effect="non-scaling-stroke"
            />
            <text
              :x="p.x + p.w / 2"
              :y="p.y + p.h / 2"
              text-anchor="middle"
              dominant-baseline="central"
              class="fill-foreground"
              :font-size="labelSize(p)"
            >
              {{ p.name }}
            </text>
            <g v-if="editing && selected === p.entityId">
              <DragGrip
                kind="resize"
                data-layout-handle
                :cx="p.x + p.w"
                :cy="p.y + p.h"
                :size="handleSize"
                @pointerdown="dragStart($event, p.entityId, 'resize')"
              />
              <DragGrip
                kind="turn"
                data-layout-turn-handle
                :cx="p.x + p.w + handleSize * 0.8"
                :cy="p.y - handleSize * 0.8"
                :size="handleSize"
                @pointerdown="dragStart($event, p.entityId, 'turn')"
              />
              <DragGrip
                kind="trash"
                data-layout-trash
                :cx="p.x - handleSize * 0.8"
                :cy="p.y - handleSize * 0.8"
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
