import { BaseAPI, route } from "../base";
import type { ValueReport, ValueSnapshotImport } from "../types/data-contracts";

export class ValueAPI extends BaseAPI {
  get() {
    return this.http.get<ValueReport>({ url: route("/value") });
  }

  importSnapshot(snapshot: ValueSnapshotImport) {
    return this.http.post<ValueSnapshotImport, void>({
      url: route("/value/history"),
      body: snapshot,
    });
  }

  deleteSnapshot(date: string) {
    return this.http.delete<void>({ url: route(`/value/history/${date}`) });
  }
}
