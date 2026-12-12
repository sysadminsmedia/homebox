import { BaseAPI, route } from "../base";
import type {
  EntityOrder,
  LayoutCreate,
  LayoutDrawingSet,
  LayoutSave,
  LayoutOut,
  LayoutSummary,
} from "../types/data-contracts";

export class LayoutsApi extends BaseAPI {
  getAll() {
    return this.http.get<LayoutSummary[]>({ url: route("/layouts") });
  }

  /** `id` is the id of the location that is the layout. */
  get(id: string) {
    return this.http.get<LayoutOut>({ url: route(`/layouts/${id}`) });
  }

  create(body: LayoutCreate) {
    return this.http.post<LayoutCreate, LayoutOut>({ url: route("/layouts"), body });
  }

  saveLayout(id: string, body: LayoutSave) {
    return this.http.put<LayoutSave, LayoutOut>({ url: route(`/layouts/${id}`), body });
  }

  setDrawing(id: string, body: LayoutDrawingSet) {
    return this.http.put<LayoutDrawingSet, LayoutOut>({ url: route(`/layouts/${id}/drawing`), body });
  }

  delete(id: string) {
    return this.http.delete<void>({ url: route(`/layouts/${id}`) });
  }

  /** Puts the listed children of `parentId` in the listed order: shelves in a rack, bins on a shelf. */
  setOrder(parentId: string, ids: string[]) {
    return this.http.put<EntityOrder, void>({ url: route(`/entities/${parentId}/order`), body: { ids } });
  }
}
