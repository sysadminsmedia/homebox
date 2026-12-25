import { describe, expect, it } from "vitest";

import type { BarcodeProduct } from "./api/types/data-contracts";
import { lookupProducts } from "./product-lookup";
import {
  defaultLookupSettings,
  enabledProviders,
  moveProvider,
  sanitizeLookupSettings,
} from "./product-lookup-settings";
import type { TResponse } from "./requests";

const reply = (status: number, data: unknown, header?: string) => async () =>
  ({
    status,
    error: status >= 400,
    data,
    response: new Response(null, {
      headers: header ? { "X-Product-Lookup-Status": header } : {},
    }),
  }) as TResponse<BarcodeProduct[]>;

describe("lookupProducts", () => {
  it("does not report a cut-off success as nothing found", async () => {
    expect(await lookupProducts(reply(200, {}))).toEqual({ products: [], problems: ["unavailable"] });
  });

  it("reads products and the problem header", async () => {
    expect(await lookupProducts(reply(204, {}, "rate-limited,surprise"))).toEqual({
      products: [],
      problems: ["rate-limited"],
    });
    expect((await lookupProducts(reply(200, [{}]))).products).toHaveLength(1);
  });

  it("reduces errors to neutral codes", async () => {
    expect((await lookupProducts(reply(429, {}))).problems).toEqual(["rate-limited"]);
    expect((await lookupProducts(reply(500, "stack trace"))).problems).toEqual(["unavailable"]);
    const hang = (signal: AbortSignal) =>
      new Promise<never>((_, reject) => signal.addEventListener("abort", () => reject(new Error("aborted"))));
    expect((await lookupProducts(hang, undefined, 5)).problems).toEqual(["timeout"]);
  });

  it("rejects when the caller cancels", async () => {
    const caller = new AbortController();
    const hang = (signal: AbortSignal) =>
      new Promise<never>((_, reject) => signal.addEventListener("abort", () => reject(new Error("aborted"))));
    const pending = lookupProducts(hang, caller.signal);
    caller.abort();
    await expect(pending).rejects.toThrow("aborted");
  });
});

describe("lookup settings", () => {
  it("defaults to sending nothing", () => {
    expect(defaultLookupSettings()).toMatchObject({
      external: false,
      images: false,
    });
    expect(sanitizeLookupSettings({ external: "yes" }).external).toBe(false);
  });

  it("keeps the stored order, drops unknown providers and appends missing ones", () => {
    const settings = sanitizeLookupSettings({
      providers: [
        { id: "discogs.com", enabled: true },
        { id: "nope", enabled: true },
        { id: "upcitemdb.com", enabled: false },
      ],
    });
    expect(settings.providers.map(p => p.id).slice(0, 2)).toEqual(["discogs.com", "upcitemdb.com"]);
    expect(settings.providers).toHaveLength(6);
    expect(enabledProviders(settings)[0]).toBe("discogs.com");
    expect(moveProvider(settings.providers, 1, -1)[0]!.id).toBe("upcitemdb.com");
    expect(moveProvider(settings.providers, 0, -1)).toBe(settings.providers);
  });
});

describe("productSearchParams", () => {
  it("sends only the options that are set", async () => {
    const { productSearchParams } = await import("./api/classes/product");
    expect(productSearchParams("1")).toEqual({ productEAN: "1" });
    expect(productSearchParams("1", { providers: [], includeImages: false })).toEqual({
      productEAN: "1",
      providers: "",
      includeImages: "false",
    });
  });
});
