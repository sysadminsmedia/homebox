import { describe, expect, test, vi } from "vitest";
import { withFallback, type Decoder } from "./decoder";

const video = {} as HTMLVideoElement;
const decoder = (decode: Decoder["decode"], interval: number) => ({ decode, interval, dispose: vi.fn() });

describe("withFallback", () => {
  test("replaces a decoder that keeps failing", async () => {
    const primary = decoder(() => Promise.reject(new Error("worker died")), 100);
    const wrapped = withFallback(primary, () => decoder(async () => ["ok"], 200));

    for (let i = 0; i < 3; i++) await expect(wrapped.decode(video)).rejects.toThrow();
    expect(primary.dispose).toHaveBeenCalledOnce();
    expect(wrapped.interval).toBe(200);
    expect(await wrapped.decode(video)).toEqual(["ok"]);
  });

  test("keeps a decoder that only fails now and then", async () => {
    let calls = 0;
    const primary = decoder(async () => {
      if (++calls % 3 === 0) return ["ok"];
      throw new Error("bad frame");
    }, 100);
    const fallback = vi.fn();
    const wrapped = withFallback(primary, fallback);

    for (let i = 0; i < 12; i++) await wrapped.decode(video).catch(() => {});
    expect(fallback).not.toHaveBeenCalled();
  });
});
