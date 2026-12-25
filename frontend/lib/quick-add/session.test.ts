import { describe, expect, it, vi } from "vitest";

import {
  buildItemPayload,
  createItem,
  emptySession,
  itemName,
  parseSession,
  sessionProblem,
  uploadPhotos,
  type DraftPhoto,
  type SessionConfig,
} from "./session";

const config = (patch: Partial<SessionConfig> = {}): SessionConfig => ({
  ...emptySession().config,
  baseName: "Holiday Box",
  locationId: "loc",
  ...patch,
});

const photo = (id: string, primary = false) => ({ id, primary, photoName: `${id}.jpg` }) as DraftPhoto;

const reply = (status: number, data: unknown = {}) => ({ status, error: status >= 400, data });

describe("naming and validation", () => {
  it("numbers the trimmed base name", () => {
    expect(itemName("  Holiday Box ", 3)).toBe("Holiday Box 3");
  });

  it("needs a name, a whole number and a location", () => {
    expect(sessionProblem(config())).toBeNull();
    expect(sessionProblem(config({ baseName: "  " }))).toBe("name_required");
    expect(sessionProblem(config({ nextNumber: 1.5 }))).toBe("number");
    expect(sessionProblem(config({ nextNumber: Number.NaN }))).toBe("number");
    expect(sessionProblem(config({ locationId: "" }))).toBe("location");
  });

  it("limits the full name to 255 bytes, not characters", () => {
    // 126 two-byte characters and " 1" make 254 bytes.
    expect(sessionProblem(config({ baseName: "é".repeat(126) }))).toBeNull();
    expect(sessionProblem(config({ baseName: "é".repeat(127) }))).toBe("name_too_long");
    // The number can grow the name past the limit.
    expect(sessionProblem(config({ baseName: "a".repeat(253), nextNumber: 9 }))).toBeNull();
    expect(sessionProblem(config({ baseName: "a".repeat(253), nextNumber: 10 }))).toBe("name_too_long");
  });
});

describe("buildItemPayload", () => {
  it("puts the box code in a text custom field and the item in the location", () => {
    const payload = buildItemPayload(config({ nextNumber: 2, boxCode: " A-7 " }), "type", ["t", "t"]);
    expect(payload).toMatchObject({ name: "Holiday Box 2", parentId: "loc", entityTypeId: "type", tagIds: ["t"] });
    expect(payload.fields).toMatchObject([{ type: "text", name: "Box Code", textValue: "A-7" }]);
  });

  it("adds no field without a box code", () => {
    expect(buildItemPayload(config(), "type", []).fields).toEqual([]);
  });
});

describe("createItem", () => {
  it.each([
    [reply(201, { id: "x" }), "saved"],
    [reply(400), "rejected"],
    [reply(404), "rejected"],
    [reply(408), "uncertain"],
    [reply(500), "uncertain"],
    [reply(502), "uncertain"],
    // A captive portal, or a body cut off on the way
    [reply(201, {}), "uncertain"],
  ])("reads %j as %s", async (response, kind) => {
    const request = vi.fn(async () => response);
    expect((await createItem(request)).kind).toBe(kind);
    expect(request).toHaveBeenCalledTimes(1);
  });

  it("does not retry after a network failure", async () => {
    const request = vi.fn(async () => Promise.reject(new TypeError("Failed to fetch")));
    expect((await createItem(request)).kind).toBe("uncertain");
    expect(request).toHaveBeenCalledTimes(1);
  });

  it("aborts a request that takes too long", async () => {
    const outcome = await createItem(
      signal => new Promise((_, reject) => signal.addEventListener("abort", () => reject(new Error("aborted")))),
      5
    );
    expect(outcome.kind).toBe("uncertain");
  });
});

describe("uploadPhotos", () => {
  it("sends the chosen primary first, one at a time", async () => {
    const calls: string[] = [];
    let running = 0;
    const failed = await uploadPhotos(
      async (sent, primary) => {
        expect(++running).toBe(1);
        await new Promise(resolve => setTimeout(resolve, 1));
        running--;
        calls.push(`${sent.id}:${primary}`);
        return { error: false };
      },
      [photo("a"), photo("b", true), photo("c")]
    );
    expect(calls).toEqual(["b:true", "a:false", "c:false"]);
    expect(failed).toEqual([]);
  });

  it("makes the first photo that gets through the primary and carries on after failures", async () => {
    const calls: string[] = [];
    const failed = await uploadPhotos(
      async (sent, primary) => {
        calls.push(`${sent.id}:${primary}`);
        if (sent.id === "a") throw new TypeError("offline");
        return { error: sent.id === "b" };
      },
      [photo("a", true), photo("b"), photo("c"), photo("d")]
    );
    expect(calls).toEqual(["a:true", "b:true", "c:true", "d:false"]);
    expect(failed.map(p => p.id)).toEqual(["a", "b"]);
  });

  it("aborts an upload that takes too long before starting the next", async () => {
    const events: string[] = [];
    const failed = await uploadPhotos(
      (sent, _, signal) => {
        events.push(`start ${sent.id}`);
        if (sent.id === "b") return Promise.resolve({ error: false });
        return new Promise((_, reject) =>
          signal.addEventListener("abort", () => {
            events.push(`abort ${sent.id}`);
            reject(new Error("aborted"));
          })
        );
      },
      [photo("a", true), photo("b")],
      5
    );
    expect(events).toEqual(["start a", "abort a", "start b"]);
    expect(failed.map(p => p.id)).toEqual(["a"]);
  });
});

describe("parseSession", () => {
  it("survives junk", () => {
    expect(parseSession(null)).toEqual(emptySession());
    expect(parseSession("{")).toEqual(emptySession());
    expect(parseSession('{"config":{"tagIds":[1,"a"]},"pending":{"x":{}},"reports":[null]}')).toMatchObject({
      config: { tagIds: ["a"], nextNumber: 1 },
      pending: {},
      reports: [],
    });
  });
});
