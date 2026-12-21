<script setup lang="ts">
  // Beside the floor plan while it is drawn: buttons that add a wall, a dashed line, a room, a bench, a round thing, a
  // door gap, an odd shape, a label, furniture or a picture; then the picked shape's own settings typed in (ends,
  // corners, place and size, turn, name), its order and deleting it. Nothing is written until the floor plan is saved.
  import { useI18n } from "vue-i18n";
  import { Button } from "@/components/ui/button";
  import * as D from "~~/lib/layouts/floorplan";
  import { FURNITURE, type Furniture } from "~~/lib/layouts/furniture";

  const props = defineProps<{ shape: D.Shape | null; width: number; height: number }>();
  const emit = defineEmits<{
    add: [what: D.NewShape];
    furniture: [piece: Furniture];
    corner: [how: "add" | "remove"];
    picture: [file: File];
    size: [width: number, height: number];
    change: [patch: Partial<D.Shape>, step: "push" | "replace"];
    reorder: [to: "front" | "back"];
    remove: [];
  }>();

  const { t } = useI18n();

  const ADD: D.NewShape[] = ["wall", "dashed", "room", "bench", "round", "door", "outline", "label"];
  const PIECES = Object.keys(FURNITURE) as Furniture[];
  const STYLES: D.BoxStyle[] = ["room", "bench", "round", "door"];
  const OUTLINE_STYLES: D.OutlineStyle[] = ["room", "bench", "wall"];

  const num = (e: Event) => Number((e.target as HTMLInputElement).value);
  function set(field: string, e: Event, step: "push" | "replace" = "push"): void {
    const v = num(e);
    if (Number.isFinite(v)) {
      emit("change", { [field]: v } as Partial<D.Shape>, step);
    }
  }
  // A drag of the slider is one undo step: its first change is a new step, the rest replace it.
  let sliding = false;
  function slide(e: Event, end = false): void {
    set("rotate", e, sliding ? "replace" : "push");
    sliding = !end;
  }
  // One corner of an outline moved to a typed place.
  function setCorner(i: number, axis: 0 | 1, e: Event): void {
    const s = props.shape;
    const v = num(e);
    if (s?.kind !== "outline" || !Number.isFinite(v)) {
      return;
    }
    const points = s.points.map((p, j) => (j === i ? (axis ? [p[0], v] : [v, p[1]]) : p));
    emit("change", { points } as Partial<D.Shape>, "push");
  }
  function size(field: "width" | "height", e: Event): void {
    const v = num(e);
    if (Number.isFinite(v)) {
      emit("size", field === "width" ? v : props.width, field === "height" ? v : props.height);
    }
  }
  function pickFile(e: Event): void {
    const input = e.target as HTMLInputElement;
    const file = input.files?.[0];
    if (file) {
      emit("picture", file);
    }
    input.value = "";
  }

  // Fields for a box's or picture's place and size, or a wall's two ends.
  const fields = computed<[string, string, number][]>(() => {
    const s = props.shape;
    if (!s) {
      return [];
    }
    if (s.kind === "wall") {
      return [
        ["x1", "start_x", s.x1],
        ["y1", "start_y", s.y1],
        ["x2", "end_x", s.x2],
        ["y2", "end_y", s.y2],
      ];
    }
    if (s.kind === "label") {
      return [
        ["x", "left", s.x],
        ["y", "top", s.y],
      ];
    }
    if (s.kind === "box" || s.kind === "item" || s.kind === "picture") {
      return [
        ["x", "left", s.x],
        ["y", "top", s.y],
        ["w", "width", s.w],
        ["h", "height", s.h],
      ];
    }
    return [];
  });
  const turns = computed(() => {
    const s = props.shape;
    return s && (s.kind === "box" || s.kind === "item" || s.kind === "label" || s.kind === "picture") ? s : null;
  });

  const field = "w-24 rounded-md border bg-background px-2 py-1 text-sm";
  const group = "flex flex-col gap-2 border-t pt-3";
</script>

<template>
  <aside class="flex w-full flex-col gap-3 rounded-md border bg-card p-3 text-sm lg:w-72" data-layout-drawing-panel>
    <fieldset class="flex flex-col gap-2">
      <legend class="mb-1 font-semibold">{{ t("layout.dp.add") }}</legend>
      <div class="flex flex-wrap gap-1">
        <Button v-for="w in ADD" :key="w" variant="outline" size="sm" :data-add="w" @click="emit('add', w)">
          {{ t(`layout.dp.kind.${w}`) }}
        </Button>
        <label class="inline-flex cursor-pointer items-center rounded-md border px-3 py-1 hover:bg-muted">
          {{ t("layout.dp.picture") }}
          <input
            type="file"
            class="sr-only"
            accept="image/svg+xml,image/png,image/jpeg,image/gif,image/webp,.svg"
            data-add="picture"
            @change="pickFile"
          />
        </label>
      </div>
    </fieldset>

    <fieldset class="flex flex-col gap-2">
      <legend class="mb-1 font-semibold">{{ t("layout.dp.furniture") }}</legend>
      <div class="flex flex-wrap gap-1">
        <Button
          v-for="p in PIECES"
          :key="p"
          variant="outline"
          size="sm"
          :data-furniture="p"
          @click="emit('furniture', p)"
        >
          {{ FURNITURE[p].name }}
        </Button>
      </div>
    </fieldset>

    <template v-if="shape && shape.kind !== 'other'">
      <div :class="group">
        <h3 class="font-semibold" data-shape-name>{{ D.shapeName(shape) }}</h3>

        <label v-if="shape.kind === 'label'" class="flex flex-col gap-1">
          {{ t("layout.dp.text") }}
          <input
            :value="shape.text"
            :class="field"
            data-field="text"
            @change="emit('change', { text: ($event.target as HTMLInputElement).value }, 'push')"
          />
        </label>
        <label v-if="shape.kind === 'label'" class="flex items-center gap-2">
          <input
            type="checkbox"
            :checked="shape.small"
            data-field="small"
            @change="emit('change', { small: ($event.target as HTMLInputElement).checked }, 'push')"
          />
          {{ t("layout.dp.small") }}
        </label>
        <label v-if="shape.kind === 'wall'" class="flex items-center gap-2">
          <input
            type="checkbox"
            :checked="shape.dashed"
            data-field="dashed"
            @change="emit('change', { dashed: ($event.target as HTMLInputElement).checked }, 'push')"
          />
          {{ t("layout.dp.dashed") }}
        </label>
        <label v-if="shape.kind === 'box'" class="flex flex-col gap-1">
          {{ t("layout.dp.style") }}
          <select
            :value="shape.style"
            :class="field + ' w-full'"
            data-field="style"
            @change="emit('change', { style: ($event.target as HTMLSelectElement).value as D.BoxStyle }, 'push')"
          >
            <option v-for="v in STYLES" :key="v" :value="v">{{ t(`layout.dp.box.${v}`) }}</option>
          </select>
        </label>

        <template v-if="shape.kind === 'outline'">
          <label class="flex flex-col gap-1">
            {{ t("layout.dp.style") }}
            <select
              :value="shape.style"
              :class="field + ' w-full'"
              data-field="outline-style"
              @change="emit('change', { style: ($event.target as HTMLSelectElement).value as D.OutlineStyle }, 'push')"
            >
              <option v-for="v in OUTLINE_STYLES" :key="v" :value="v">{{ t(`layout.dp.outline.${v}`) }}</option>
            </select>
          </label>
          <label class="flex items-center gap-2">
            <input
              type="checkbox"
              :checked="shape.closed"
              data-field="closed"
              @change="emit('change', { closed: ($event.target as HTMLInputElement).checked }, 'push')"
            />
            {{ t("layout.dp.closed") }}
          </label>
          <fieldset class="grid grid-cols-2 gap-2">
            <legend class="mb-1 font-semibold">{{ t("layout.dp.corners") }}</legend>
            <template v-for="(p, i) in shape.points" :key="i">
              <label class="flex flex-col gap-1">
                {{ i + 1 }}, {{ t("layout.dp.left") }}
                <input
                  type="number"
                  :value="p[0]"
                  :class="field"
                  :data-corner="`${i}x`"
                  @change="setCorner(i, 0, $event)"
                />
              </label>
              <label class="flex flex-col gap-1">
                {{ i + 1 }}, {{ t("layout.dp.top") }}
                <input
                  type="number"
                  :value="p[1]"
                  :class="field"
                  :data-corner="`${i}y`"
                  @change="setCorner(i, 1, $event)"
                />
              </label>
            </template>
          </fieldset>
          <div class="flex flex-wrap gap-1">
            <Button variant="outline" size="sm" data-corner-add @click="emit('corner', 'add')">
              {{ t("layout.dp.corner_add") }}
            </Button>
            <Button
              variant="outline"
              size="sm"
              data-corner-remove
              :disabled="shape.points.length <= (shape.closed ? 3 : 2)"
              @click="emit('corner', 'remove')"
            >
              {{ t("layout.dp.corner_remove") }}
            </Button>
          </div>
        </template>
        <fieldset v-else class="grid grid-cols-2 gap-2">
          <legend class="mb-1 font-semibold">{{ t("layout.dp.place") }}</legend>
          <label v-for="[f, label, value] in fields" :key="f" class="flex flex-col gap-1">
            {{ t(`layout.dp.${label}`) }}
            <input type="number" :value="value" :class="field" :data-field="f" @change="set(f, $event)" />
          </label>
        </fieldset>

        <fieldset v-if="turns" class="flex flex-col gap-2">
          <legend class="mb-1 font-semibold">{{ t("layout.dp.turn") }}</legend>
          <input
            type="range"
            min="-180"
            max="180"
            step="1"
            :value="turns.rotate"
            data-turn="slider"
            @input="slide($event)"
            @change="slide($event, true)"
          />
          <div class="flex items-center gap-2">
            <input
              type="number"
              min="-180"
              max="180"
              :value="turns.rotate"
              :class="field"
              data-turn="number"
              @change="set('rotate', $event)"
            />
            <Button
              variant="outline"
              size="sm"
              data-turn="90"
              @click="emit('change', { rotate: turns.rotate + 90 }, 'push')"
            >
              {{ t("layout.turn_step") }}
            </Button>
          </div>
        </fieldset>

        <div class="flex flex-wrap gap-1">
          <Button variant="outline" size="sm" data-order="front" @click="emit('reorder', 'front')">
            {{ t("layout.dp.front") }}
          </Button>
          <Button variant="outline" size="sm" data-order="back" @click="emit('reorder', 'back')">
            {{ t("layout.dp.back") }}
          </Button>
          <Button variant="destructive" size="sm" data-shape-remove @click="emit('remove')">
            {{ t("global.delete") }}
          </Button>
        </div>
      </div>
    </template>
    <p v-else-if="shape" class="text-muted-foreground">{{ t("layout.dp.other") }}</p>
    <p v-else class="text-muted-foreground">{{ t("layout.dp.pick") }}</p>

    <fieldset :class="group + ' grid grid-cols-2 gap-2'">
      <legend class="mb-1 font-semibold">{{ t("layout.dp.size") }}</legend>
      <label class="flex flex-col gap-1">
        {{ t("layout.width") }}
        <input
          type="number"
          min="100"
          max="10000"
          :value="width"
          :class="field"
          data-map-size="width"
          @change="size('width', $event)"
        />
      </label>
      <label class="flex flex-col gap-1">
        {{ t("layout.height") }}
        <input
          type="number"
          min="100"
          max="10000"
          :value="height"
          :class="field"
          data-map-size="height"
          @change="size('height', $event)"
        />
      </label>
      <p class="col-span-2 text-muted-foreground">{{ t("layout.dp.size_hint") }}</p>
    </fieldset>
  </aside>
</template>
