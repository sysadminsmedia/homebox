import { describe, expect, test, vi } from "vitest";
import { setTorch, torchSupported, videoTrack } from "./torch";

const track = (capabilities?: unknown) =>
  (capabilities === undefined ? {} : { getCapabilities: () => capabilities }) as MediaStreamTrack;

describe("torchSupported", () => {
  test("accepts the boolean and the sequence forms of the capability", () => {
    expect(torchSupported(track({ torch: true }))).toBe(true);
    expect(torchSupported(track({ torch: [false, true] }))).toBe(true);
  });

  test("is false without a torch or without getCapabilities", () => {
    expect(torchSupported(track({}))).toBe(false);
    expect(torchSupported(track({ torch: false }))).toBe(false);
    expect(torchSupported(track({ torch: [false] }))).toBe(false);
    expect(torchSupported(track())).toBe(false);
    expect(torchSupported(null)).toBe(false);
  });
});

test("setTorch applies an advanced constraint", async () => {
  const applyConstraints = vi.fn().mockResolvedValue(undefined);
  await setTorch({ applyConstraints } as unknown as MediaStreamTrack, true);
  expect(applyConstraints).toHaveBeenCalledWith({ advanced: [{ torch: true }] });
});

test("videoTrack reads the first track of the element's stream", () => {
  const first = {};
  expect(videoTrack({ srcObject: { getVideoTracks: () => [first] } } as unknown as HTMLVideoElement)).toBe(first);
  expect(videoTrack({ srcObject: null } as HTMLVideoElement)).toBeNull();
  expect(videoTrack(undefined)).toBeNull();
});
