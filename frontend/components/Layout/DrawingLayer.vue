<script setup lang="ts">
  // The floor plan's shapes, drawn inside the map while it is edited. A shape drags to move; the picked one shows
  // handles: a wall's two ends, an outline's corners, a box's, furniture's or picture's far corner (turned with it) to
  // resize, and a turn handle off its top-right corner to turn it about its middle. Holding Shift while dragging a wall's
  // end or an outline's corner keeps the line to it at a multiple of 15 degrees, and a turn in 15 degree steps. The arrow keys move the picked shape (with Shift, ten at a time)
  // and Delete removes it. Clicking the empty map drops the pick.
  import { onBeforeUnmount } from "vue";
  import * as D from "~~/lib/layouts/floorplan";
  import { furnitureSvg } from "~~/lib/layouts/furniture";
  import DragGrip from "./DragGrip.vue";

  const props = defineProps<{ drawing: D.Drawing; picked: string | null; grip: number }>();
  const emit = defineEmits<{
    pick: [id: string | null];
    change: [id: string, patch: Partial<D.Shape>, step: "push" | "replace"];
    remove: [id: string];
  }>();

  /** What a drag holds: the whole shape, a wall's end, the far corner, or an outline's corner by its index. */
  type Handle = "move" | "end1" | "end2" | "corner" | "turn" | number;
  interface Drag {
    id: string;
    handle: Handle;
    from: D.Shape;
    x: number;
    y: number;
    sx: number;
    sy: number;
    moved: boolean;
    svg: SVGSVGElement | null;
  }
  let drag: Drag | null = null;

  /** A pointer's place in map units, through the map's own scaling; 1:1 where the page cannot say (tests). */
  function at(svg: SVGSVGElement | null, e: PointerEvent): { x: number; y: number } {
    const ctm = svg?.getScreenCTM?.();
    if (!ctm || typeof DOMPoint === "undefined") return { x: e.clientX, y: e.clientY };
    const p = new DOMPoint(e.clientX, e.clientY).matrixTransform(ctm.inverse());
    return { x: p.x, y: p.y };
  }

  function down(e: PointerEvent, s: D.Shape, handle: Handle): void {
    if (e.button !== 0 || s.kind === "other") return;
    e.stopPropagation();
    emit("pick", s.id);
    const svg = (e.currentTarget as SVGElement).ownerSVGElement;
    const p = at(svg, e);
    drag = {
      id: s.id,
      handle,
      from: s,
      x: p.x,
      y: p.y,
      sx: e.clientX,
      sy: e.clientY,
      moved: false,
      svg,
    };
    // Followed on the window, so a quick drag that leaves the shape still moves it.
    window.addEventListener("pointermove", drift);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", up);
  }

  /** A wall end at a multiple of 15 degrees from the other end, as far from it as the pointer. */
  function snapped(ox: number, oy: number, x: number, y: number): { x: number; y: number } {
    const len = Math.hypot(x - ox, y - oy);
    const a = (Math.round((Math.atan2(y - oy, x - ox) * 180) / Math.PI / 15) * 15 * Math.PI) / 180;
    return { x: ox + len * Math.cos(a), y: oy + len * Math.sin(a) };
  }

  function drift(e: PointerEvent): void {
    if (!drag) return;
    // A press that barely moves is a click, which picks the shape.
    if (!drag.moved && Math.abs(e.clientX - drag.sx) < 4 && Math.abs(e.clientY - drag.sy) < 4) return;
    const step = drag.moved ? "replace" : "push";
    drag.moved = true;
    const p = at(drag.svg, e);
    const dx = p.x - drag.x;
    const dy = p.y - drag.y;
    const s = drag.from;
    let patch: Partial<D.Shape> = {};
    if (drag.handle === "move") patch = D.moved(s, dx, dy);
    else if (s.kind === "wall") {
      const end1 = drag.handle === "end1";
      let x = (end1 ? s.x1 : s.x2) + dx;
      let y = (end1 ? s.y1 : s.y2) + dy;
      if (e.shiftKey) ({ x, y } = snapped(end1 ? s.x2 : s.x1, end1 ? s.y2 : s.y1, x, y));
      patch = end1 ? { x1: x, y1: y } : { x2: x, y2: y };
    } else if (s.kind === "outline" && typeof drag.handle === "number") {
      const i = drag.handle;
      const [px, py] = s.points[i]!;
      let x = px + dx;
      let y = py + dy;
      // Snapped against the corner before it (the last one, for the first corner of a closed outline).
      const prev = s.points[i > 0 ? i - 1 : s.closed ? s.points.length - 1 : 1];
      if (e.shiftKey && prev) ({ x, y } = snapped(prev[0], prev[1], x, y));
      patch = { points: s.points.map((p, j) => (j === i ? [x, y] : p)) };
    } else if (s.kind === "box" || s.kind === "item" || s.kind === "picture") {
      if (drag.handle === "turn") {
        // The turn the pointer has made about the shape's middle since the press.
        const [cx, cy] = centre(s);
        const by = Math.atan2(p.y - cy, p.x - cx) - Math.atan2(drag.y - cy, drag.x - cx);
        const rotate = s.rotate + (by * 180) / Math.PI;
        patch = { rotate: e.shiftKey ? Math.round(rotate / 15) * 15 : rotate };
      } else patch = D.resized(s, dx, dy);
    }
    emit("change", drag.id, patch, step);
  }
  function up(): void {
    drag = null;
    window.removeEventListener("pointermove", drift);
    window.removeEventListener("pointerup", up);
    window.removeEventListener("pointercancel", up);
  }
  onBeforeUnmount(up);

  const ARROWS: Record<string, [number, number]> = {
    ArrowLeft: [-1, 0],
    ArrowRight: [1, 0],
    ArrowUp: [0, -1],
    ArrowDown: [0, 1],
  };
  function onKey(e: KeyboardEvent, s: D.Shape): void {
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      emit("pick", s.id);
      return;
    }
    if (e.key === "Delete" || e.key === "Backspace") {
      e.preventDefault();
      emit("remove", s.id);
      return;
    }
    const arrow = ARROWS[e.key];
    if (!arrow) return;
    e.preventDefault();
    const by = e.shiftKey ? 10 : 1;
    emit("pick", s.id);
    emit("change", s.id, D.moved(s, arrow[0] * by, arrow[1] * by), "push");
  }

  /** Markup drawn elsewhere, alone in an SVG the size of the map, as a data: URL. */
  const otherPicture = (markup: string) =>
    "data:image/svg+xml;charset=utf-8," +
    encodeURIComponent(
      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${props.drawing.width} ${props.drawing.height}">${markup}</svg>`
    );
  const turn = (r: number, cx: number, cy: number) => (r ? `rotate(${r} ${cx} ${cy})` : undefined);
  const centre = (s: D.Sized) => [s.x + s.w / 2, s.y + s.h / 2] as const;
  /** A piece of furniture drawn for its size, as a data: URL, so it stretches without its lines thickening. */
  const itemPicture = (s: D.Item) =>
    "data:image/svg+xml;charset=utf-8," +
    encodeURIComponent(
      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${s.w} ${s.h}" width="${s.w}" height="${s.h}">${furnitureSvg(s.piece, s.w, s.h)}</svg>`
    );
  /** The middle of an outline along one axis: where its trash can goes, as no corner suits it. */
  const meanOf = (pts: [number, number][], axis: 0 | 1) =>
    pts.reduce((n, p) => n + p[axis], 0) / Math.max(pts.length, 1);
  const points = (s: D.Outline) => s.points.map(p => p.join(",")).join(" ");
</script>

<template>
  <!-- eslint-disable tailwindcss/no-custom-classname -->
  <g class="drawing">
    <rect
      class="floor"
      x="0"
      y="0"
      :width="props.drawing.width"
      :height="props.drawing.height"
      @pointerdown="emit('pick', null)"
    />
    <template v-for="s in props.drawing.shapes" :key="s.id">
      <!-- Drawn elsewhere: shown as it is, not editable, and as a picture so nothing in it runs in the page. -->
      <image
        v-if="s.kind === 'other'"
        class="other"
        :data-shape="s.id"
        x="0"
        y="0"
        :width="props.drawing.width"
        :height="props.drawing.height"
        :href="otherPicture(s.markup)"
      />
      <g
        v-else
        class="shape"
        :class="{ on: picked === s.id }"
        :data-shape="s.id"
        :data-kind="s.kind"
        tabindex="0"
        role="button"
        :aria-pressed="picked === s.id"
        :aria-label="D.shapeName(s)"
        @pointerdown="down($event, s, 'move')"
        @keydown="onKey($event, s)"
      >
        <template v-if="s.kind === 'wall'">
          <line :class="s.dashed ? 'dashed' : 'wall'" :x1="s.x1" :y1="s.y1" :x2="s.x2" :y2="s.y2" />
          <!-- A wide invisible line, so a thin wall is easy to grab. -->
          <line class="hit" :x1="s.x1" :y1="s.y1" :x2="s.x2" :y2="s.y2" :stroke-width="grip" />
        </template>
        <ellipse
          v-else-if="s.kind === 'box' && s.style === 'round'"
          class="round"
          :cx="s.x + s.w / 2"
          :cy="s.y + s.h / 2"
          :rx="s.w / 2"
          :ry="s.h / 2"
          :transform="turn(s.rotate, ...centre(s))"
        />
        <rect
          v-else-if="s.kind === 'box'"
          :class="s.style"
          :x="s.x"
          :y="s.y"
          :width="s.w"
          :height="s.h"
          :rx="s.style === 'bench' ? 3 : undefined"
          :transform="turn(s.rotate, ...centre(s))"
        />
        <text
          v-else-if="s.kind === 'label'"
          :class="{ small: s.small }"
          :x="s.x"
          :y="s.y"
          text-anchor="middle"
          :transform="turn(s.rotate, s.x, s.y)"
        >
          {{ s.text }}
        </text>
        <template v-else-if="s.kind === 'outline'">
          <polygon v-if="s.closed" :class="['poly', s.style]" :points="points(s)" />
          <template v-else>
            <polyline class="poly wall" :points="points(s)" />
            <polyline class="hit" :points="points(s)" :stroke-width="grip" />
          </template>
        </template>
        <image
          v-else-if="s.kind === 'item'"
          :href="itemPicture(s)"
          :x="s.x"
          :y="s.y"
          :width="s.w"
          :height="s.h"
          preserveAspectRatio="none"
          :transform="turn(s.rotate, ...centre(s))"
        />
        <image
          v-else-if="s.kind === 'picture'"
          :href="s.href"
          :x="s.x"
          :y="s.y"
          :width="s.w"
          :height="s.h"
          preserveAspectRatio="none"
          :transform="turn(s.rotate, ...centre(s))"
        />
      </g>
    </template>
    <!-- The picked shape's handles, over every shape so they can always be grabbed. -->
    <template v-for="s in props.drawing.shapes" :key="`h-${s.id}`">
      <g v-if="picked === s.id && s.kind === 'wall'" class="handles">
        <circle data-handle="end1" :cx="s.x1" :cy="s.y1" :r="grip / 2" @pointerdown="down($event, s, 'end1')" />
        <circle data-handle="end2" :cx="s.x2" :cy="s.y2" :r="grip / 2" @pointerdown="down($event, s, 'end2')" />
        <DragGrip
          kind="trash"
          data-handle="trash"
          :cx="(s.x1 + s.x2) / 2"
          :cy="(s.y1 + s.y2) / 2 - grip"
          :size="grip"
          @pointerdown.stop
          @click="emit('remove', s.id)"
        />
      </g>
      <g v-else-if="picked === s.id && s.kind === 'outline'" class="handles">
        <circle
          v-for="(p, i) in s.points"
          :key="i"
          :data-handle="`p${i}`"
          :cx="p[0]"
          :cy="p[1]"
          :r="grip / 2"
          @pointerdown="down($event, s, i)"
        />
        <DragGrip
          kind="trash"
          data-handle="trash"
          :cx="meanOf(s.points, 0)"
          :cy="meanOf(s.points, 1)"
          :size="grip"
          @pointerdown.stop
          @click="emit('remove', s.id)"
        />
      </g>
      <g v-else-if="picked === s.id && s.kind === 'label'" class="handles">
        <DragGrip
          kind="trash"
          data-handle="trash"
          :cx="s.x"
          :cy="s.y - grip * 2"
          :size="grip"
          @pointerdown.stop
          @click="emit('remove', s.id)"
        />
      </g>
      <g
        v-else-if="picked === s.id && (s.kind === 'box' || s.kind === 'item' || s.kind === 'picture')"
        class="handles"
        :transform="turn(s.rotate, ...centre(s))"
      >
        <rect class="outline" :x="s.x" :y="s.y" :width="s.w" :height="s.h" />
        <DragGrip
          kind="trash"
          data-handle="trash"
          :cx="s.x - grip * 0.8"
          :cy="s.y - grip * 0.8"
          :size="grip"
          @pointerdown.stop
          @click="emit('remove', s.id)"
        />
        <DragGrip
          kind="resize"
          data-handle="corner"
          :cx="s.x + s.w"
          :cy="s.y + s.h"
          :size="grip"
          @pointerdown="down($event, s, 'corner')"
        />
        <DragGrip
          kind="turn"
          data-handle="turn"
          :cx="s.x + s.w + grip * 0.8"
          :cy="s.y - grip * 0.8"
          :size="grip"
          @pointerdown="down($event, s, 'turn')"
        />
      </g>
    </template>
  </g>
</template>

<style scoped>
  .floor {
    fill: transparent;
  }
  .shape {
    cursor: grab;
    outline: none;
    touch-action: none;
  }
  .wall {
    stroke: #14202a;
    stroke-width: 4;
    stroke-linecap: square;
  }
  .dashed {
    stroke: #55636d;
    stroke-width: 2;
    stroke-dasharray: 10 7;
  }
  .hit {
    stroke: transparent;
  }
  .room {
    fill: #fff;
    stroke: #14202a;
    stroke-width: 4;
  }
  .bench,
  .round {
    fill: #f6f6f7;
    stroke: #55636d;
    stroke-width: 2;
  }
  .poly.wall {
    fill: none;
    stroke-linejoin: miter;
  }
  polyline.hit {
    fill: none;
  }
  /* A door gap is the floor's colour; while drawing, a faint dashed edge shows where it is. */
  .door {
    fill: #fff;
    stroke: #9aa6ae;
    stroke-width: 1;
    stroke-dasharray: 3 3;
  }
  text {
    font:
      700 22px Arial,
      Helvetica,
      sans-serif;
    fill: #55636d;
    user-select: none;
  }
  text.small {
    font-size: 15px;
  }
  .other {
    pointer-events: none;
  }
  .shape.on .wall,
  .shape.on .room,
  .shape.on .bench,
  .shape.on .round {
    stroke: hsl(var(--primary));
  }
  .shape.on text {
    fill: hsl(var(--primary));
  }
  .shape:focus-visible .hit {
    stroke: rgba(0, 120, 200, 0.25);
  }
  .handles .outline {
    fill: none;
    stroke: hsl(var(--primary));
    stroke-width: 2;
    stroke-dasharray: 6 4;
    pointer-events: none;
  }
  .handles > circle {
    fill: hsl(var(--background));
    stroke: hsl(var(--foreground));
    stroke-width: 2;
    cursor: move;
  }
</style>
