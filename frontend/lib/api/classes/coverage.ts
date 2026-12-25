import { BaseAPI, route } from "../base";
import type { CoverageReport } from "../types/data-contracts";

export class CoverageAPI extends BaseAPI {
  get() {
    return this.http.get<CoverageReport>({ url: route("/coverage") });
  }
}
