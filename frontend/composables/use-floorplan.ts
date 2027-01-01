// Drawing a layout's floor plan: shapes added, moved, resized, turned and deleted, with undo, saved to HomeBox as an
// SVG attachment of the layout's location that is also the layout's drawing. It starts from the layout's drawing; with
// none, from nothing. The file keeps the companion app's format, so either can open the other's floor plan.
import type { Ref } from "vue";
import { EditHistory } from "~~/lib/layouts/history";
import * as D from "~~/lib/layouts/floorplan";
import type { Furniture } from "~~/lib/layouts/furniture";
import { madeByEditor, newDrawingTitle } from "~~/lib/layouts/drawings";
import { aspectOf, dataUrl, pictureType } from "~~/lib/layouts/pictures";
import type { LayoutOut } from "~~/lib/api/types/data-contracts";
import { AttachmentTypes } from "~~/lib/api/types/non-generated";

export function useFloorplan(layout: Ref<LayoutOut | null | undefined>, reload: () => Promise<void>) {
  const api = useUserApi();
  const drawing = shallowRef<D.Drawing | null>(null);
  const picked = ref<string | null>(null);
  const canUndo = ref(false);
  const saving = ref(false);
  const starting = ref(false);
  const error = ref("");
  // Set when a save worked but the old drawing file could not be removed.
  const cleanup = ref(false);
  // Counts opens and cancels, so an open that finishes after the drawing was closed or the layout changed is dropped.
  let session = 0;
  // The size the server has for the layout, which a partly failed save may have changed.
  const committed = ref({ width: 0, height: 0 });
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

  // The drawing the layout has in HomeBox now.
  async function current(l: LayoutOut): Promise<D.Drawing> {
    if (!l.drawingId) {
      return D.emptyDrawing(l.width, l.height);
    }
    const res = await fetch(api.authURL(`/entities/${l.id}/attachments/${l.drawingId}`));
    if (!res.ok) {
      throw new Error(String(res.status));
    }
    const file = await res.blob();
    const type = await pictureType(file);
    if (type === "image/svg+xml") {
      return D.parseDrawing(await file.text(), l.width, l.height);
    }
    if (type) {
      const url = await dataUrl(file, type);
      return D.pictureDrawing(url, l.width, l.height, await aspectOf(file, type, url));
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
      committed.value = { width: l.width, height: l.height };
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
    const reach = {
      w: Math.max(0, ...l.placements.map(p => p.x + p.w)),
      h: Math.max(0, ...l.placements.map(p => p.y + p.h)),
    };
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

  // Writes the drawing as an SVG attachment of the layout's location and makes it the layout's drawing, then removes
  // the floor plan files it replaces. Pictures someone attached themselves stay.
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
        const { error: sizeError } = await api.layouts.saveLayout(l.id, {
          placements: [],
          remove: [],
          width: d.width,
          height: d.height,
        });
        if (sizeError) {
          throw new Error("size");
        }
        committed.value = { width: d.width, height: d.height };
        sizeWritten = true;
      }
      const { data: before, error: lookup } = await api.items.get(l.id);
      if (lookup || !before) {
        throw new Error("lookup");
      }
      // A name no one else's upload shares, so the new file is found by its title alone.
      const title = newDrawingTitle();
      const file = new Blob([D.drawingSvg(d)], { type: "image/svg+xml" });
      const { data: added, error: addError } = await api.items.attachments.add(
        l.id,
        file,
        title,
        AttachmentTypes.Attachment,
        false
      );
      if (addError || !added) {
        throw new Error("upload");
      }
      const known = new Set((before?.attachments ?? []).map(a => a.id));
      const made = added.attachments?.find(a => !known.has(a.id) && a.title === title);
      if (!made) {
        throw new Error("upload");
      }
      const { error: setError } = await api.layouts.setDrawing(l.id, { attachmentId: made.id });
      if (setError) {
        throw new Error("drawing");
      }
      // Only the drawing it replaces, and only when the editor made it: a drawing someone attached (and set through
      // the API or an import) stays, whatever its title.
      cleanup.value = false;
      const replaced = l.drawingId ? before.attachments?.find(a => a.id === l.drawingId) : undefined;
      if (l.drawingId && l.drawingId !== made.id && madeByEditor(replaced)) {
        try {
          const gone = await api.items.attachments.delete(l.id, l.drawingId);
          cleanup.value = !!gone.error;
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
