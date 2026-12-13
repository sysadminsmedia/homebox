// Drawing a layout's floor plan: shapes added, moved, resized, turned and deleted, with undo. It is saved to HomeBox as
// two attachments of the layout's location: an SVG to edit again and a PNG that is the primary photo shown under the
// racks. It starts from the layout's SVG, else its photo; with neither, from nothing. The SVG keeps the companion
// app's format, so either can open the other's floor plan.
import type { Ref } from "vue";
import { EditHistory } from "~~/lib/map/history";
import * as D from "~~/lib/map/floorplan";
import type { Furniture } from "~~/lib/map/furniture";
import { aspectOf, dataUrl, pictureType } from "~~/lib/map/pictures";
import { rackReach } from "~~/lib/map/mapEdit";
import { replacedBy, sourceSvgOf } from "~~/lib/map/mapDrawing";
import type { MapPlan } from "~~/lib/map/mapPlan";
import { AttachmentTypes } from "~~/lib/api/types/non-generated";

// The shapes drawn as a PNG at the layout's own size, for the photo under the racks.
function renderPng(svg: string, width: number, height: number): Promise<Blob | null> {
  return new Promise(resolve => {
    const url = URL.createObjectURL(new Blob([svg], { type: "image/svg+xml" }));
    const img = new Image();
    img.onload = () => {
      const canvas = document.createElement("canvas");
      canvas.width = width;
      canvas.height = height;
      const ctx = canvas.getContext("2d");
      if (!ctx) {
        URL.revokeObjectURL(url);
        resolve(null);
        return;
      }
      ctx.drawImage(img, 0, 0, width, height);
      URL.revokeObjectURL(url);
      canvas.toBlob(resolve, "image/png");
    };
    img.onerror = () => {
      URL.revokeObjectURL(url);
      resolve(null);
    };
    img.src = url;
  });
}

// writeSize stores a changed width and height on the layout (the page owns how that is written).
export function useFloorplan(
  layout: Ref<MapPlan | null | undefined>,
  reload: () => Promise<void>,
  writeSize: (size: { width: number; height: number }) => Promise<boolean>
) {
  const api = useUserApi();
  const drawing = shallowRef<D.Drawing | null>(null);
  const picked = ref<string | null>(null);
  const canUndo = ref(false);
  const saving = ref(false);
  const starting = ref(false);
  const error = ref("");
  // Set when a save worked but an old floor plan file could not be removed.
  const cleanup = ref(false);
  // Counts opens and cancels, so an open that finishes after the drawing was closed or the layout changed is dropped.
  let session = 0;
  // The size the server has for the layout, which a partly failed save may have changed.
  const committed = ref({ width: 0, height: 0 });
  // Old editor files that a failed save left behind, per layout, to remove with the next save that works.
  const stale = new Map<string, Set<string>>();
  let history: EditHistory<D.Drawing> | null = null;
  // The shape a drag or a run of typed numbers last changed, so the next change to it replaces that step.
  let last: string | null = null;

  const changes = computed(() => (history && drawing.value ? D.drawingChanges(history.start, drawing.value) : []));
  // A size the server has that the drawing no longer has still needs saving.
  const sizeDirty = computed(
    () =>
      !!drawing.value &&
      (drawing.value.width !== committed.value.width || drawing.value.height !== committed.value.height)
  );
  const dirty = computed(() => changes.value.length > 0 || sizeDirty.value);
  const shape = computed(() =>
    picked.value ? (drawing.value?.shapes.find(s => s.id === picked.value) ?? null) : null
  );
  const active = computed(() => drawing.value !== null);

  const fileUrl = (l: MapPlan, id: string) => api.authURL(`/entities/${l.id}/attachments/${id}`);

  // The drawing the layout has in HomeBox now: its SVG, else the picture under the racks.
  async function current(l: MapPlan): Promise<D.Drawing> {
    const { width, height } = l.size;
    const { data: loc, error: lookup } = await api.items.getLocation(l.id);
    if (lookup || !loc) {
      throw new Error("lookup");
    }
    const source = sourceSvgOf(loc?.attachments);
    const id = source?.id ?? l.backdrop;
    if (!id) {
      return D.emptyDrawing(width, height);
    }
    const res = await fetch(fileUrl(l, id));
    if (!res.ok) {
      throw new Error(String(res.status));
    }
    const file = await res.blob();
    const type = await pictureType(file);
    if (type === "image/svg+xml") {
      return D.parseDrawing(await file.text(), width, height);
    }
    if (type) {
      const url = await dataUrl(file, type);
      return D.pictureDrawing(url, width, height, await aspectOf(file, type, url));
    }
    // A file that is there but is not a picture must not open as an empty drawing: saving would replace it.
    throw new Error("unreadable");
  }

  async function begin(): Promise<boolean> {
    const l = layout.value;
    if (!l || starting.value) {
      return false;
    }
    starting.value = true;
    error.value = "";
    const mine = ++session;
    try {
      const d = await current(l);
      if (mine !== session || layout.value?.id !== l.id) {
        return false;
      }
      committed.value = { width: l.size.width, height: l.size.height };
      history = new EditHistory(d);
      drawing.value = d;
      canUndo.value = false;
      picked.value = null;
      last = null;
      return true;
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
      return false;
    } finally {
      starting.value = false;
    }
  }

  function apply(next: D.Drawing, step: "push" | "replace" = "push"): void {
    // The drawing is being saved; an edit now would be lost when the editor closes.
    if (!history || saving.value) {
      return;
    }
    if (step === "replace") {
      history.replace(next);
    } else {
      history.push(next);
    }
    drawing.value = history.current;
    canUndo.value = history.canUndo;
  }
  const stepFor = (id: string, step: "push" | "replace") => {
    const out = step === "replace" && last === id ? "replace" : "push";
    last = id;
    return out;
  };

  function pick(id: string | null): void {
    picked.value = id;
    last = null;
  }
  function change(id: string, patch: Partial<D.Shape>, step: "push" | "replace" = "push"): void {
    if (drawing.value) {
      apply(D.changeShape(drawing.value, id, patch), stepFor(id, step));
    }
  }
  function add(what: D.NewShape): void {
    if (!drawing.value) {
      return;
    }
    const out = D.addShape(drawing.value, what);
    apply(out.drawing);
    pick(out.id);
  }
  function addFurniture(piece: Furniture): void {
    if (!drawing.value) {
      return;
    }
    const out = D.addFurniture(drawing.value, piece);
    apply(out.drawing);
    pick(out.id);
  }
  // Gives an outline one more corner, or takes its last one away.
  function corner(id: string, how: "add" | "remove"): void {
    last = null;
    if (drawing.value) {
      apply(how === "add" ? D.addCorner(drawing.value, id) : D.removeCorner(drawing.value, id));
    }
  }
  // Adds a picture file (SVG, PNG, JPEG, GIF or WebP) in the middle of the layout.
  async function addPicture(file: Blob): Promise<void> {
    if (!drawing.value) {
      return;
    }
    const mine = session;
    const type = await pictureType(file);
    if (!type) {
      error.value = "not a picture";
      return;
    }
    error.value = "";
    const url = await dataUrl(file, type);
    const aspect = await aspectOf(file, type, url);
    // Read the drawing only now: it may have been edited, or closed, while the file was read.
    if (mine !== session || !drawing.value) {
      return;
    }
    const out = D.addPicture(drawing.value, url, aspect);
    apply(out.drawing);
    pick(out.id);
  }
  function remove(id: string): void {
    if (!drawing.value) {
      return;
    }
    apply(D.removeShape(drawing.value, id));
    if (picked.value === id) {
      picked.value = null;
    }
    last = null;
  }
  function reorder(id: string, to: "front" | "back"): void {
    last = null;
    if (drawing.value) {
      apply(D.reorder(drawing.value, id, to));
    }
  }
  // Changes the layout's size (saved with the floor plan); it cannot go under the racks already on it.
  function resize(width: number, height: number): void {
    const d = drawing.value;
    const l = layout.value;
    if (!d || !l) {
      return;
    }
    const { width: reachW, height: reachH } = rackReach(l.racks);
    // Sizes are whole numbers when saved, so a turned rack's edge is rounded up, not left to be rounded down.
    const reach = { w: Math.ceil(reachW), h: Math.ceil(reachH) };
    last = null;
    apply(D.resizeDrawing(d, width, height, reach));
  }
  function undo(): void {
    if (!history || saving.value) {
      return;
    }
    drawing.value = history.undo();
    canUndo.value = history.canUndo;
    if (picked.value && !drawing.value.shapes.some(s => s.id === picked.value)) {
      picked.value = null;
    }
    last = null;
  }
  function cancel(): void {
    session++;
    history = null;
    drawing.value = null;
    picked.value = null;
    error.value = "";
  }

  // Whether the layout has the photo a save named layout-<stamp>.png as its primary photo; null when that cannot be read.
  async function photoKept(id: string, stamp: number): Promise<boolean | null> {
    const { data, error: lookup } = await api.items.getLocation(id).catch(() => ({ data: null, error: true }));
    if (lookup || !data) {
      return null;
    }
    return (data.attachments ?? []).some(a => a.primary && a.title === `layout-${stamp}.png`);
  }

  // Writes the drawing as an SVG to edit again and a PNG primary photo, then removes the floor plan files this editor
  // wrote earlier. Pictures someone attached themselves, and the companion app's files, stay.
  async function save(): Promise<boolean> {
    const l = layout.value;
    const d = drawing.value;
    if (!l || !d || !history || !dirty.value) {
      return false;
    }
    saving.value = true;
    error.value = "";
    let sizeWritten = false;
    try {
      if (sizeDirty.value) {
        if (!(await writeSize({ width: d.width, height: d.height }))) {
          throw new Error("size");
        }
        committed.value = { width: d.width, height: d.height };
        sizeWritten = true;
      }
      const { data: before, error: lookup } = await api.items.getLocation(l.id);
      if (lookup || !before) {
        throw new Error("lookup");
      }
      // Files from an earlier failed save stay on the list until they are removed.
      const old = new Set([...(stale.get(l.id) ?? []), ...replacedBy(before?.attachments).map(a => a.id)]);
      stale.set(l.id, old);
      const svg = D.drawingSvg(d);
      const png = await renderPng(svg, d.width, d.height);
      if (!png) {
        throw new Error("png");
      }
      // The source svg goes first and the png, the photo the layout shows, last: the photo that ends up primary then
      // always has its own svg, even when two windows save at once, and a failed save leaves the old pair as it was.
      const stamp = Date.now();
      const file = new Blob([svg], { type: "image/svg+xml" });
      const source = await api.items.attachments.add(
        l.id,
        file,
        `layout-${stamp}.svg`,
        AttachmentTypes.Attachment,
        false
      );
      if (source.error) {
        throw new Error("upload");
      }
      const photo = await api.items.attachments
        .add(l.id, png, `layout-${stamp}.png`, AttachmentTypes.Photo, true)
        .catch(() => null);
      if (!photo || photo.error) {
        // The server may have kept the photo and still answered with an error, so look before taking the svg back: an
        // svg whose photo is the primary one is that photo's source. If the look fails, keep the svg and retry later.
        const written = source.data.attachments?.find(a => a.title === `layout-${stamp}.svg`);
        if (written) {
          const kept = await photoKept(l.id, stamp);
          if (kept === false) {
            const undone = await api.items.attachments.delete(l.id, written.id).catch(() => null);
            if (!undone || undone.error) {
              old.add(written.id);
            }
          } else if (kept === null) {
            old.add(written.id);
          }
        }
        throw new Error("upload");
      }
      cleanup.value = false;
      for (const id of old) {
        try {
          const gone = await api.items.attachments.delete(l.id, id);
          if (gone.error) {
            cleanup.value = true;
          } else {
            old.delete(id);
          }
        } catch {
          cleanup.value = true;
        }
      }
      cancel();
      await reload();
      return true;
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
      if (sizeWritten) {
        // The layout has the new size now: show it, so the next open and save start from what the server has.
        await reload().catch(() => undefined);
      }
      return false;
    } finally {
      saving.value = false;
    }
  }

  return {
    drawing,
    picked,
    shape,
    changes,
    dirty,
    canUndo,
    saving,
    starting,
    error,
    cleanup,
    active,
    begin,
    pick,
    change,
    add,
    addFurniture,
    corner,
    addPicture,
    remove,
    reorder,
    resize,
    undo,
    cancel,
    save,
  };
}
