import { afterEach, describe, expect, it, vi } from "vitest";
import { effectScope } from "vue";

import { useCameraCapture } from "./use-camera-capture";

function fakeTrack() {
  return {
    readyState: "live",
    muted: false,
    stop: vi.fn(),
    onmute: undefined as undefined | (() => void),
    onunmute: undefined as undefined | (() => void),
    onended: undefined as undefined | (() => void),
  };
}

function setup(getUserMedia?: () => Promise<unknown>, play = async () => {}) {
  const track = fakeTrack();
  const stream = { getTracks: () => [track], getVideoTracks: () => [track] };
  vi.stubGlobal("navigator", {
    mediaDevices: { getUserMedia: getUserMedia ?? (async () => stream) },
  });
  const camera = effectScope().run(() => useCameraCapture())!;
  camera.video.value = { play, srcObject: null, readyState: 4, videoWidth: 0 } as unknown as HTMLVideoElement;
  return { camera, track, stream };
}

afterEach(() => vi.unstubAllGlobals());

describe("useCameraCapture", () => {
  it("follows the track through interruptions", async () => {
    const { camera, track } = setup();
    await camera.start();
    expect(camera.status.value).toBe("live");
    track.onmute!();
    expect(camera.status.value).toBe("interrupted");
    track.onunmute!();
    expect(camera.status.value).toBe("live");
    track.onended!();
    expect(camera.status.value).toBe("error");
  });

  it("takes no picture without a frame or from a muted track", async () => {
    const { camera, track } = setup();
    await camera.start();
    expect(camera.capture()).toBeNull();
    track.muted = true;
    expect(camera.capture()).toBeNull();
  });

  it.each([
    ["NotAllowedError", "denied"],
    ["NotFoundError", "no-camera"],
    ["NotReadableError", "error"],
  ])("reports %s as %s", async (name, status) => {
    const { camera } = setup(async () => Promise.reject(Object.assign(new Error(), { name })));
    await camera.start();
    expect(camera.status.value).toBe(status);
  });

  it("offers a retry when the video will not play", async () => {
    const { camera, track } = setup(undefined, async () => Promise.reject(new Error("blocked")));
    await camera.start();
    expect(camera.status.value).toBe("error");
    expect(track.stop).toHaveBeenCalled();
  });

  it("copes with a browser without a camera API", async () => {
    vi.stubGlobal("navigator", {});
    const camera = effectScope().run(() => useCameraCapture())!;
    await camera.start();
    expect(camera.status.value).toBe("unsupported");
  });

  it("closes a stream that arrives after it was stopped", async () => {
    let arrive!: (stream: unknown) => void;
    const { camera, track, stream } = setup(() => new Promise(resolve => (arrive = resolve)));
    const starting = camera.start();
    camera.stop();
    arrive(stream);
    await starting;
    expect(track.stop).toHaveBeenCalled();
    expect(camera.status.value).toBe("idle");
  });
});
