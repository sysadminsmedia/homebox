import { describe, expect, test } from "vitest";
import type { EntityOut, EntitySummary, EntityUpdate } from "../api/types/data-contracts";
import { applyBoxCode, plannedPair, toEntityUpdate, type BulkApi } from "./bulk";
import { draftFrom } from "./fields";
import { findBoxEntities, type BoxApi, type BoxMatch } from "./match";
import { afterLookup, createScanGuard, FORGET_AFTER_MS, resolveScan, RETRY_AFTER_MS, scannedDraft } from "./scan";

type Entry = { id: string; code?: string; raw?: string; location?: boolean };

const fieldsOf = (e: Entry) =>
  [
    ["Box Code", e.code],
    ["Box Code Raw Value", e.raw],
  ].flatMap(([name, textValue]) => (textValue ? [{ name, type: "text", textValue }] : []));

/** Matches the server: exact values, any of them, items unless locations are asked for. */
function fakeApi(entries: Entry[]): BoxApi {
  return {
    async getAll(q) {
      const items = entries.filter(
        e => !!e.location === !!q.isLocation && fieldsOf(e).some(f => q.fields!.includes(`${f.name}=${f.textValue}`))
      );
      return { data: { items: items as unknown as EntitySummary[] }, error: false };
    },
    async get(id) {
      return { data: { fields: fieldsOf(entries.find(e => e.id === id)!) as never }, error: false };
    },
    fields: {
      async getAllValues() {
        return { data: [...new Set(entries.flatMap(e => (e.code ? [e.code] : [])))], error: false };
      },
    },
  };
}

const ids = async (result: Promise<EntitySummary[] | BoxMatch>) => {
  const found = await result;
  return (Array.isArray(found) ? found : found.entries).map(e => e.id).sort();
};

describe("matching modes", () => {
  const api = fakeApi([
    { id: "scanned", code: "A1", raw: "L|A1" },
    { id: "typed", code: "a1" },
    { id: "crate", code: "A1", location: true },
    { id: "renamed", code: "Z", raw: "L|B2" },
    { id: "coded", code: "B2" },
    { id: "other", code: "C3" },
  ]);
  const scan = { raw: "L|A1", codes: ["A1"] };

  test("compatible includes the whole box of a raw match", async () => {
    expect(await ids(findBoxEntities(api, scan, "compatible"))).toEqual(["crate", "scanned", "typed"]);
  });

  test("compatible lets the raw match decide what the label means", async () => {
    expect(await ids(findBoxEntities(api, { raw: "L|B2", codes: ["B2"] }, "compatible"))).toEqual(["renamed"]);
  });

  test("compatible falls back to the normalised code", async () => {
    expect(await ids(findBoxEntities(api, { raw: "new", codes: [" c3 "] }, "compatible"))).toEqual(["other"]);
  });

  test("names the box by what is stored, not by what the label reads as", async () => {
    for (const mode of ["compatible", "strict"] as const) {
      expect((await findBoxEntities(api, { raw: "L|B2", codes: ["L|B2"] }, mode)).codes).toEqual(["Z"]);
    }
  });

  test("learns the codes of every raw match, however many", async () => {
    const many = fakeApi([
      ...Array.from({ length: 10 }, (_, i) => ({ id: `a${i}`, code: "A", raw: "L" })),
      { id: "late", code: "B", raw: "L" },
      { id: "typed-b", code: "B" },
    ]);
    const match = await findBoxEntities(many, { raw: "L", codes: ["L"] }, "compatible");
    expect(match.codes).toEqual(["A", "B"]);
    expect(match.entries.map(e => e.id)).toContain("typed-b");
  });

  test("strict is the raw value only", async () => {
    expect(await ids(findBoxEntities(api, scan, "strict"))).toEqual(["scanned"]);
    expect(await ids(findBoxEntities(api, { raw: "A1", codes: ["A1"] }, "strict"))).toEqual([]);
  });

  test("code only ignores raw values", async () => {
    expect(await ids(findBoxEntities(api, { raw: "L|B2", codes: ["B2"] }, "code"))).toEqual(["coded"]);
  });

  test("an API error is not reported as an empty box", async () => {
    const broken = { ...api, getAll: async () => ({ data: { items: [] }, error: true }) };
    await expect(findBoxEntities(broken, scan, "strict")).rejects.toThrow();
  });

  test("matches saved 12-digit UPC-A and 8-digit UPC-E box labels without confusing EAN-8 with UPC-A", async () => {
    const upcApi = fakeApi([
      { id: "upca-box", code: "042100005264", raw: "042100005264" },
      { id: "upce-box", code: "04252614", raw: "04252614" },
      { id: "unrelated-upca", code: "123456000070", raw: "123456000070" },
    ]);
    // Expanded 13-digit UPCE read matches both 12-digit UPC-A and legacy 8-digit UPC-E stored values.
    expect(
      await ids(findBoxEntities(upcApi, { raw: "0042100005264", codes: ["0042100005264"], format: "UPCE" }, "strict"))
    ).toEqual(["upca-box", "upce-box"]);
    expect(
      await ids(findBoxEntities(upcApi, { raw: "0042100005264", codes: ["0042100005264"], format: "UPCE" }, "code"))
    ).toEqual(["upca-box", "upce-box"]);
    // UPC-A read matches saved 12-digit UPC-A without matching an 8-digit label.
    expect(
      await ids(findBoxEntities(upcApi, { raw: "042100005264", codes: ["042100005264"], format: "UPCA" }, "compatible"))
    ).toEqual(["upca-box"]);
    // An EAN-8 label starting with 0 or 1 never matches an unrelated UPC-A box.
    expect(
      await ids(findBoxEntities(upcApi, { raw: "12345670", codes: ["12345670"], format: "EAN8" }, "strict"))
    ).toEqual([]);
    expect(
      await ids(findBoxEntities(upcApi, { raw: "12345670", codes: ["12345670"], format: "EAN8" }, "compatible"))
    ).toEqual([]);
    // A Code 128 label matching a 12-digit box does not pull in a distinct 13-digit leading-zero box.
    const c128Api = fakeApi([
      { id: "c128-12", code: "042100005264", raw: "042100005264" },
      { id: "c128-13", code: "0042100005264", raw: "0042100005264" },
    ]);
    expect(
      await ids(
        findBoxEntities(c128Api, { raw: "042100005264", codes: ["042100005264"], format: "Code128" }, "compatible")
      )
    ).toEqual(["c128-12"]);
  });
});

describe("scan resolution", () => {
  const rules = [
    {
      id: "r",
      name: "r",
      enabled: true,
      pattern: { type: "query" as const, host: "labels.example.com", path: "/box", param: "id" },
      samples: [],
    },
  ];
  const origin = "https://home.example.org";
  const resolve = (raw: string, format = "QR_CODE", base?: string) => resolveScan(raw, format, rules, { origin, base });

  test("this server's links open directly", () => {
    expect(resolve(`${origin}/item/abc`)).toEqual({ kind: "navigate", path: "/item/abc" });
    expect(resolve("/location/abc")).toEqual({ kind: "navigate", path: "/location/abc" });
    expect(resolve(`${origin}/hb/item/abc`, "QR_CODE", "/hb/")).toEqual({ kind: "navigate", path: "/item/abc" });
  });

  test("a configured label is a box, even though it is a web address", () => {
    expect(resolve("https://labels.example.com/box?id=2ZQJ9")).toMatchObject({
      kind: "box",
      ruleMatched: true,
      codes: ["2ZQJ9"],
    });
  });

  test("another host's address is looked up first and can still be followed", () => {
    expect(resolve("https://old.example.org/item/abc")).toMatchObject({
      kind: "box",
      ruleMatched: false,
      path: "/item/abc",
    });
  });

  test("bare digits may be a box code before they are an asset ID", () => {
    expect(resolve("000-042")).toMatchObject({ kind: "box", codes: ["000-042"], path: "/assets/000-042" });
    expect(resolve("96385074", "EAN_8")).toMatchObject({ kind: "box", path: undefined });
  });

  test("a recognised label never leads to its address, even when the lookup failed", () => {
    const known = resolve("https://labels.example.com/box?id=1");
    const unknown = resolve("https://old.example.org/item/abc");
    if (known.kind !== "box" || unknown.kind !== "box") throw new Error("expected boxes");
    // A failed lookup finds nothing.
    expect(afterLookup(known, { found: 0, isProduct: false })).toBe("box");
    expect(afterLookup(unknown, { found: 0, isProduct: false })).toBe("path");
    expect(afterLookup(unknown, { found: 2, isProduct: false })).toBe("box");
    expect(afterLookup(known, { found: 0, isProduct: true })).toBe("stay");
  });

  test("a scan fills in the code and keeps the exact payload", () => {
    const { draft, unknownUrl } = scannedDraft("https://labels.example.com/box?id=2ZQJ9", rules);
    expect(draft.code).toBe("2ZQJ9");
    expect(draft.anchor.raw).toBe("https://labels.example.com/box?id=2ZQJ9");
    expect(unknownUrl).toBe(false);
    expect(scannedDraft("https://unknown.example.com/q", rules).unknownUrl).toBe(true);
  });

  test("the guard ignores a label that led nowhere and stale lookups", () => {
    const guard = createScanGuard();
    const current = guard.ticket();
    guard.markMissed("x");
    expect(guard.shouldProcess("x")).toBe(false);
    expect(guard.shouldProcess("y")).toBe(true);
    guard.reset();
    expect(current()).toBe(false);
    expect(guard.shouldProcess("x")).toBe(true);
  });

  test("the guard keeps multiple labels in view suppressed without evicting each other, and forgets once out of view", () => {
    let time = 1000;
    const guard = createScanGuard(() => time);
    guard.markMissed("A");
    guard.markMissed("B");
    // Both A and B stay in frame: neither evicts the other even past FORGET_AFTER_MS.
    for (let i = 0; i < 5; i++) {
      time += 500;
      guard.observe(["A", "B"]);
      expect(guard.shouldProcess("A")).toBe(false);
      expect(guard.shouldProcess("B")).toBe(false);
    }
    // Pan to B only across several frames: B stays refreshed while A expires after FORGET_AFTER_MS.
    for (let i = 0; i < 3; i++) {
      time += 500;
      guard.observe(["B"]);
    }
    expect(guard.shouldProcess("B")).toBe(false);
    expect(guard.shouldProcess("A")).toBe(true);

    // Moving to an empty scene (no observe calls) for >= FORGET_AFTER_MS expires B even when B returns first.
    time += FORGET_AFTER_MS;
    guard.observe(["B"]);
    expect(guard.shouldProcess("B")).toBe(true);
  });

  test("the guard asks again about a label whose lookup failed, after a while, per payload", () => {
    let time = 1000;
    const guard = createScanGuard(() => time);
    guard.markFailed("x");
    time += 1000;
    guard.markFailed("y");
    expect(guard.shouldProcess("x")).toBe(false);
    expect(guard.shouldProcess("y")).toBe(false);
    time += RETRY_AFTER_MS - 1000;
    expect(guard.shouldProcess("x")).toBe(true);
    expect(guard.shouldProcess("y")).toBe(false);
    time += 1000;
    expect(guard.shouldProcess("y")).toBe(true);
    guard.markFailed("x");
    guard.reset();
    expect(guard.shouldProcess("x")).toBe(true);
  });
});

describe("bulk assignment", () => {
  const entity = (id: string, raw: string, extra: Record<string, unknown> = {}) =>
    ({
      id,
      name: id,
      parent: { id: "p" },
      locationId: "loc",
      entityType: { id: "type" },
      tags: [{ id: "t" }],
      fields: [
        { id: "c", name: "Colour", type: "text", textValue: "red" },
        { id: "b", name: "Box Code", type: "text", textValue: "A1" },
        { id: "r", name: "Box Code Raw Value", type: "text", textValue: raw },
      ],
      ...extra,
    }) as unknown as EntityOut;

  function bulkApi(entities: EntityOut[], children: Partial<EntitySummary>[] = []) {
    const saved: EntityUpdate[] = [];
    const api: BulkApi = {
      get: async id => ({ data: entities.find(e => e.id === id)!, error: false }),
      getAll: async () => ({ data: { items: children as EntitySummary[] }, error: false }),
      update: async (_, body) => {
        saved.push(body);
        return { data: null, error: false };
      },
    };
    return { api, saved };
  }

  test("round-trips parent, own location, type and tags", () => {
    expect(toEntityUpdate(entity("a", "x"))).toMatchObject({
      parentId: "p",
      locationId: "loc",
      entityTypeId: "type",
      tagIds: ["t"],
    });
  });

  test("entries sharing a code keep their own raw values", async () => {
    const { api, saved } = bulkApi([entity("a", "one"), entity("b", "two")]);
    const draft = draftFrom({ code: "A1", raw: "" });
    expect(await applyBoxCode(api, [{ id: "a", name: "a" }], { draft })).toMatchObject({ updated: 0 });
    expect(saved).toHaveLength(0);
    expect(plannedPair({ code: "A1", raw: "two" }, { draft: draftFrom({ code: "B", raw: "" }) })).toEqual({
      code: "B",
      raw: "",
    });
  });

  test("a scanned label is given to every entry", () => {
    const draft = { code: "A1", anchor: { code: "A1", raw: "scan" } };
    expect(plannedPair({ code: "A1", raw: "old" }, { draft })).toEqual({ code: "A1", raw: "scan" });
  });

  test("decides nothing from offline copies", async () => {
    const draft = draftFrom({ code: "B", raw: "" });
    const { api, saved } = bulkApi([entity("a", "one", { syncChildEntityLocations: true })]);
    const cachedEntity: BulkApi = { ...api, get: async id => ({ ...(await api.get(id)), fromCache: true }) };
    expect(await applyBoxCode(cachedEntity, [{ id: "a", name: "a" }], { draft })).toMatchObject({ failed: ["a"] });
    const cachedChildren: BulkApi = { ...api, getAll: async q => ({ ...(await api.getAll(q)), fromCache: true }) };
    expect(await applyBoxCode(cachedChildren, [{ id: "a", name: "a" }], { draft })).toMatchObject({ failed: ["a"] });
    expect(saved).toHaveLength(0);
  });

  test("removal keeps unrelated fields", async () => {
    const { api, saved } = bulkApi([entity("a", "one")]);
    await applyBoxCode(api, [{ id: "a", name: "a" }], { remove: true });
    expect(saved[0]!.fields.map(f => f.name)).toEqual(["Colour"]);
  });

  test("skips an entry whose save would move its children", async () => {
    const synced = entity("a", "one", { syncChildEntityLocations: true });
    const moved = bulkApi([synced], [{ id: "kid", location: { id: "elsewhere" } as EntitySummary }]);
    expect(await applyBoxCode(moved.api, [{ id: "a", name: "a" }], { remove: true })).toMatchObject({
      updated: 0,
      skipped: ["a"],
    });
    expect(moved.saved).toHaveLength(0);
    const following = bulkApi([synced], [{ id: "kid" }]);
    expect(await applyBoxCode(following.api, [{ id: "a", name: "a" }], { remove: true })).toMatchObject({ updated: 1 });
  });
});
