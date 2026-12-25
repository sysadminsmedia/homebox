import { expect, test, vi } from "vitest";
import { acquireStream } from "./stream";

function fakeStream() {
  const stop = vi.fn();
  return { stream: { getTracks: () => [{ stop }] } as unknown as MediaStream, stop };
}

test("hands over the stream while the request is still wanted", async () => {
  const { stream, stop } = fakeStream();
  const getUserMedia = vi.fn().mockResolvedValue(stream);
  await expect(acquireStream({ video: true }, () => true, { getUserMedia })).resolves.toBe(stream);
  expect(getUserMedia).toHaveBeenCalledWith({ video: true });
  expect(stop).not.toHaveBeenCalled();
});

test("stops a superseded stream, even when it arrives last", async () => {
  const older = fakeStream();
  const newer = fakeStream();
  const resolve: Array<(s: MediaStream) => void> = [];
  const media = { getUserMedia: () => new Promise<MediaStream>(r => resolve.push(r)) };
  let session = 1;
  const first = acquireStream({}, () => session === 1, media);
  session = 2;
  const second = acquireStream({}, () => session === 2, media);

  resolve[1]!(newer.stream);
  resolve[0]!(older.stream);

  await expect(second).resolves.toBe(newer.stream);
  await expect(first).resolves.toBeNull();
  expect(older.stop).toHaveBeenCalled();
  expect(newer.stop).not.toHaveBeenCalled();
});
