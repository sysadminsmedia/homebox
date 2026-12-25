import { describe, expect, test, vi } from "vitest";
import { createScanSession } from "./scan-session";

type Callback = (result: string) => void;

function fakeStream() {
  const stop = vi.fn();
  return { stream: { getTracks: () => [{ stop }] } as unknown as MediaStream, stop };
}

/** getUserMedia and the readers' attach step, both resolved by hand. */
function harness() {
  const requests: Array<{ resolve: (s: MediaStream) => void; reject: (e: unknown) => void }> = [];
  const readers: Array<{ reset: ReturnType<typeof vi.fn>; attached: () => void; emit: Callback }> = [];
  const media = {
    getUserMedia: () => new Promise<MediaStream>((resolve, reject) => requests.push({ resolve, reject })),
  };
  const session = createScanSession<string>(() => {
    const reader = { reset: vi.fn(), attached: () => {}, emit: (() => {}) as Callback };
    readers.push(reader);
    return {
      reset: reader.reset,
      decodeFromStream: (_stream, _video, callback) => {
        reader.emit = callback;
        return new Promise<void>(resolve => (reader.attached = resolve));
      },
    };
  }, media);
  return { session, requests, readers };
}

const video = {} as HTMLVideoElement;
const settle = () => new Promise(resolve => setTimeout(resolve));

describe("createScanSession", () => {
  test("decodes from the acquired stream", async () => {
    const { session, requests, readers } = harness();
    const onDecode = vi.fn();
    const started = session.start({}, video, onDecode);
    requests[0]!.resolve(fakeStream().stream);
    await settle();
    readers[0]!.attached();
    await expect(started).resolves.toBe(true);
    readers[0]!.emit("code");
    expect(onDecode).toHaveBeenCalledWith("code");
  });

  test("stops a camera that arrives after the dialog closed", async () => {
    const { session, requests, readers } = harness();
    const camera = fakeStream();
    const started = session.start({}, video, vi.fn());
    session.stop();
    requests[0]!.resolve(camera.stream);
    await expect(started).resolves.toBe(false);
    expect(camera.stop).toHaveBeenCalled();
    expect(readers).toHaveLength(0);
  });

  test("keeps the latest camera when requests resolve out of order", async () => {
    const { session, requests, readers } = harness();
    const older = fakeStream();
    const newer = fakeStream();
    const first = session.start({}, video, vi.fn());
    const second = session.start({}, video, vi.fn());
    requests[1]!.resolve(newer.stream);
    await settle();
    requests[0]!.resolve(older.stream);
    readers[0]!.attached();
    await expect(second).resolves.toBe(true);
    await expect(first).resolves.toBe(false);
    expect(older.stop).toHaveBeenCalled();
    expect(newer.stop).not.toHaveBeenCalled();
    expect(readers).toHaveLength(1);
    expect(readers[0]!.reset).not.toHaveBeenCalled();
  });

  test("shuts down a reader overtaken while attaching and ignores its results", async () => {
    const { session, requests, readers } = harness();
    const onDecode = vi.fn();
    const started = session.start({}, video, onDecode);
    requests[0]!.resolve(fakeStream().stream);
    await settle();
    session.stop();
    expect(readers[0]!.reset).toHaveBeenCalledTimes(1);
    // zxing can still resolve the old attach, and would then start decoding.
    readers[0]!.attached();
    await expect(started).resolves.toBe(false);
    expect(readers[0]!.reset).toHaveBeenCalledTimes(2);
    readers[0]!.emit("late");
    expect(onDecode).not.toHaveBeenCalled();
  });

  test("reports a failed request only while it is still wanted", async () => {
    const { session, requests } = harness();
    const stale = session.start({}, video, vi.fn());
    const current = session.start({}, video, vi.fn());
    requests[0]!.reject(new Error("stale"));
    requests[1]!.reject(new Error("busy"));
    await expect(stale).resolves.toBe(false);
    await expect(current).rejects.toThrow("busy");
  });
});
