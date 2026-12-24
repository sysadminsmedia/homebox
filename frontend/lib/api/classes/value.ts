import { BaseAPI, route } from "../base";
import type { ValueReport, ValueSnapshot } from "../types/data-contracts";

export class ValueAPI extends BaseAPI {
  get() {
    return this.http.get<ValueReport>({ url: route("/value") });
  }

  importSnapshot(snapshot: ValueSnapshot) {
    return this.http.post<ValueSnapshot, void>({
      url: route("/value/history"),
      body: snapshot,
    });
  }
}
