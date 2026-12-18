import type { Page } from "@playwright/test";
import { expect, test } from "@playwright/test";
import { BarcodeFormat, EncodeHintType, QRCodeWriter } from "@zxing/library";

const SCANNER_ERROR = "An error occurred while scanning";
const PERMISSION_DENIED = "Camera permission denied, please allow access to the camera in your browser settings";
const UNSUPPORTED = "Media Stream API is not supported without HTTPS";
const NO_SOURCES = "No video sources available";
const LAST_USED_DEVICE_ID_KEY = "homebox:lastUsedDeviceId";
const PREFERENCES_KEY = "homebox/preferences/location";

const CAMERAS = {
  frontId: "camera-front",
  backId: "camera-back",
  frontLabel: "Front Camera",
  backLabel: "Back Camera",
};

type CameraMode = "allow" | "deny" | "no-devices" | "missing-media";

type CameraAcquisition = {
  deviceId: string | null;
  liveBefore: number;
};

type CameraStub = {
  installed: string;
  installError: string;
  mode: CameraMode;
  busyRejections: number;
  maxLiveStreams: number;
  acquisitions: CameraAcquisition[];
  setMode: (mode: CameraMode) => void;
  setQr: (modules: number[][]) => void;
  clearQr: () => void;
  hideMediaDevices: () => void;
  liveStreamCount: () => number;
  liveTrackCount: () => number;
};

declare global {
  interface Window {
    __hbCameraStub?: CameraStub;
  }
}

type StubState = {
  liveStreams: number;
  liveTracks: number;
  busyRejections: number;
  maxLiveStreams: number;
  acquisitions: CameraAcquisition[];
};

function qrModules(text: string): number[][] {
  const hints = new Map<EncodeHintType, string | number>([
    // ZXing 0.21 cannot read back its own level-H QR output, so the stub uses M.
    [EncodeHintType.ERROR_CORRECTION, "M"],
    [EncodeHintType.MARGIN, 4],
  ]);
  const matrix = new QRCodeWriter().encode(text, BarcodeFormat.QR_CODE, 0, 0, hints);
  const rows: number[][] = [];
  for (let y = 0; y < matrix.getHeight(); y++) {
    const row: number[] = [];
    for (let x = 0; x < matrix.getWidth(); x++) row.push(matrix.get(x, y) ? 1 : 0);
    rows.push(row);
  }
  return rows;
}

// Page-init stub. A canvas captureStream stands in for the camera, and a second
// getUserMedia is rejected while any earlier track is still live.
function installCameraStub(config: typeof CAMERAS) {
  const outputs: Array<{ ctx: CanvasRenderingContext2D; stream: MediaStream }> = [];
  let hidden = false;
  let mode: CameraMode = "allow";
  let qr: number[][] | null = null;
  let maxLiveStreams = 0;
  let busyRejections = 0;
  let loopStarted = false;
  const acquisitions: CameraAcquisition[] = [];
  let installed = "failed";
  let installError = "";

  function paint(ctx: CanvasRenderingContext2D) {
    const width = ctx.canvas.width;
    const height = ctx.canvas.height;
    ctx.fillStyle = "#ffffff";
    ctx.fillRect(0, 0, width, height);
    const modules = qr;
    if (modules && modules.length > 0) {
      const size = modules.length;
      const scale = Math.max(1, Math.floor(Math.min(width, height) / size));
      const drawn = scale * size;
      const ox = Math.floor((width - drawn) / 2);
      const oy = Math.floor((height - drawn) / 2);
      ctx.fillStyle = "#000000";
      for (let y = 0; y < size; y++) {
        const row = modules[y];
        if (!row) continue;
        for (let x = 0; x < row.length; x++) {
          if (row[x]) ctx.fillRect(ox + x * scale, oy + y * scale, scale, scale);
        }
      }
      if (ox > 2) {
        ctx.fillStyle = Math.floor(performance.now() / 80) % 2 === 0 ? "#000000" : "#ffffff";
        ctx.fillRect(0, 0, 1, 1);
      }
      return;
    }
    ctx.fillStyle = Math.floor(performance.now() / 80) % 2 === 0 ? "#f3f3f3" : "#ffffff";
    ctx.fillRect(0, 0, width, height);
  }

  function paintLive() {
    for (const output of outputs) {
      const track = output.stream.getVideoTracks()[0] as (MediaStreamTrack & { requestFrame?: () => void }) | undefined;
      if (track?.readyState !== "live") continue;
      paint(output.ctx);
      track.requestFrame?.();
    }
  }

  function tick() {
    paintLive();
    requestAnimationFrame(tick);
  }

  function startLoop() {
    if (loopStarted) return;
    loopStarted = true;
    requestAnimationFrame(tick);
    setInterval(paintLive, 50);
  }

  function mountCanvas(): HTMLCanvasElement {
    const canvas = document.createElement("canvas");
    canvas.width = 480;
    canvas.height = 480;
    canvas.setAttribute("aria-hidden", "true");
    canvas.style.cssText =
      "position:fixed;top:0;left:0;width:480px;height:480px;opacity:0.01;pointer-events:none;z-index:-1;";
    (document.body || document.documentElement).appendChild(canvas);
    return canvas;
  }

  function createStream(): MediaStream {
    const canvas = mountCanvas();
    const ctx = canvas.getContext("2d", { alpha: false });
    if (!ctx) throw new Error("canvas 2d context unavailable");
    paint(ctx);
    const stream = canvas.captureStream(30);
    const track = stream.getVideoTracks()[0] as (MediaStreamTrack & { requestFrame?: () => void }) | undefined;
    track?.requestFrame?.();
    outputs.push({ ctx, stream });
    return stream;
  }

  // Real cameras are not instantaneous. Yield until the scanner dialog has
  // mounted its video so ZXing attaches the decode stream to that element.
  // A probe that runs before any dialog (the old header path) gives up quickly.
  async function waitForDialogVideo() {
    const started = performance.now();
    while (performance.now() - started < 1000) {
      if (document.querySelector("[role='dialog'] video")) return;
      // A probe that starts before any dialog (the old header path) must not wait forever.
      if (!document.querySelector("[role='dialog']") && performance.now() - started > 400) return;
      await new Promise(resolve => requestAnimationFrame(resolve));
    }
  }

  function liveStreamCount() {
    return outputs.filter(output => output.stream.getTracks().some(track => track.readyState === "live")).length;
  }

  function liveTrackCount() {
    return outputs.reduce(
      (total, output) => total + output.stream.getTracks().filter(track => track.readyState === "live").length,
      0
    );
  }

  function noteLive() {
    const live = liveStreamCount();
    if (live > maxLiveStreams) maxLiveStreams = live;
    return live;
  }

  function deviceIdFrom(constraints: MediaStreamConstraints | undefined) {
    const video = constraints?.video;
    if (!video || video === true) return null;
    const deviceId = video.deviceId;
    if (typeof deviceId === "string") return deviceId;
    if (deviceId && typeof deviceId === "object" && "exact" in deviceId && typeof deviceId.exact === "string") {
      return deviceId.exact;
    }
    return null;
  }

  function videoDevice(deviceId: string, label: string) {
    return {
      deviceId,
      groupId: `${deviceId}-group`,
      kind: "videoinput" as const,
      label,
      toJSON() {
        return { deviceId: this.deviceId, groupId: this.groupId, kind: this.kind, label: this.label };
      },
    };
  }

  async function getUserMedia(constraints?: MediaStreamConstraints): Promise<MediaStream> {
    if (mode === "deny") throw new DOMException("Permission denied", "NotAllowedError");
    startLoop();
    await waitForDialogVideo();
    const liveBefore = noteLive();
    if (liveBefore > 0) {
      busyRejections += 1;
      throw new DOMException("Could not start video source", "NotReadableError");
    }
    const stream = createStream();
    acquisitions.push({ deviceId: deviceIdFrom(constraints), liveBefore });
    noteLive();
    return stream;
  }

  async function enumerateDevices() {
    if (mode === "no-devices") {
      return [
        {
          deviceId: "microphone",
          groupId: "microphone-group",
          kind: "audioinput" as const,
          label: "Microphone",
          toJSON() {
            return { deviceId: this.deviceId, groupId: this.groupId, kind: this.kind, label: this.label };
          },
        },
      ];
    }
    return [videoDevice(config.frontId, config.frontLabel), videoDevice(config.backId, config.backLabel)];
  }

  const fake = {
    getUserMedia,
    enumerateDevices,
    getSupportedConstraints: () => ({ deviceId: true, facingMode: true, width: true, height: true }),
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    dispatchEvent: () => true,
    ondevicechange: null,
  };

  try {
    Object.defineProperty(navigator, "mediaDevices", {
      configurable: true,
      enumerable: true,
      get() {
        return hidden ? undefined : fake;
      },
    });
    installed = "instance";
  } catch (error) {
    installError = String(error);
    const media = navigator.mediaDevices;
    if (media) {
      media.getUserMedia = getUserMedia;
      media.enumerateDevices = enumerateDevices;
      installed = "patch";
    }
  }

  window.__hbCameraStub = {
    installed,
    installError,
    get mode() {
      return mode;
    },
    set mode(next: CameraMode) {
      mode = next;
    },
    get busyRejections() {
      return busyRejections;
    },
    get maxLiveStreams() {
      return maxLiveStreams;
    },
    get acquisitions() {
      return acquisitions;
    },
    setMode(next) {
      mode = next;
    },
    setQr(modules) {
      qr = modules;
    },
    clearQr() {
      qr = null;
    },
    hideMediaDevices() {
      hidden = true;
      if (installed === "patch") {
        Object.defineProperty(navigator, "mediaDevices", {
          configurable: true,
          get() {
            return undefined;
          },
        });
      }
    },
    liveStreamCount,
    liveTrackCount,
  };

  startLoop();
}

async function login(page: Page) {
  // Log in through the API and write the session straight into the cookie jar. Driving
  // the login form doesn't work on webkit: the backend sets its auth cookies with
  // Domain=localhost, and WebKit rejects a Domain attribute on a single-label host
  // (https://bugs.webkit.org/show_bug.cgi?id=160368), so the app bounces back to the
  // login page. addCookies bypasses Set-Cookie parsing. The login form itself is
  // covered by login.browser.spec.ts.
  const response = await page.request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: "demodemo", stayLoggedIn: false },
  });
  expect(response.ok()).toBe(true);
  const { token, attachmentToken } = await response.json();
  const origin = new URL(test.info().project.use.baseURL ?? "http://localhost:3000").origin;
  const cookie = (name: string, value: string, httpOnly: boolean) => ({
    name,
    value,
    url: origin,
    httpOnly,
    sameSite: "Lax" as const,
  });
  await page
    .context()
    .addCookies([
      cookie("hb.auth.token", String(token).replace(/^Bearer /, ""), true),
      cookie("hb.auth.remember", "false", true),
      cookie("hb.auth.session", "true", false),
      cookie("hb.auth.attachment_token", attachmentToken, false),
    ]);
  await page.goto("/home");
  await expect(page).toHaveURL("/home");

  // WebKit re-renders the layout while the post-login home page loads, which
  // detaches the header buttons. Let it settle before the tests click them.
  await page.waitForLoadState("networkidle");
  await expect(page.getByRole("heading", { name: "Quick Statistics" })).toBeVisible();
}

function scannerDialog(page: Page) {
  return page.getByRole("dialog").filter({ has: page.getByRole("heading", { name: "Scanner", exact: true }) });
}

async function stubState(page: Page): Promise<StubState> {
  return page.evaluate(() => {
    const stub = window.__hbCameraStub;
    if (!stub) throw new Error("camera stub missing");
    return {
      liveStreams: stub.liveStreamCount(),
      liveTracks: stub.liveTrackCount(),
      busyRejections: stub.busyRejections,
      maxLiveStreams: stub.maxLiveStreams,
      acquisitions: stub.acquisitions.map(item => ({ deviceId: item.deviceId, liveBefore: item.liveBefore })),
    };
  });
}

async function openScannerButton(page: Page) {
  // Re-resolve and retry if the header re-renders under the click, and never
  // click again once the dialog is open.
  await expect(async () => {
    if (!(await scannerDialog(page).isVisible())) {
      await page.getByRole("button", { name: "Scanner", exact: true }).click({ timeout: 5_000 });
    }
    await expect(scannerDialog(page)).toBeVisible({ timeout: 5_000 });
  }).toPass({ timeout: 30_000 });
}

async function closeScanner(page: Page) {
  await scannerDialog(page).getByRole("button", { name: "Close", exact: true }).click();
  await expect(scannerDialog(page)).toBeHidden();
}

async function expectSingleLivePreview(page: Page) {
  const video = scannerDialog(page).locator("video");
  await expect
    .poll(
      async () => {
        const attached = (await video.count()) > 0;
        const playing = attached
          ? await video.evaluate((el: HTMLVideoElement) => {
              return (
                el.srcObject instanceof MediaStream &&
                el.readyState >= 2 &&
                !el.paused &&
                !el.ended &&
                el.videoWidth > 0 &&
                el.currentTime > 0
              );
            })
          : false;
        const errorVisible = await scannerDialog(page).getByText(SCANNER_ERROR).isVisible();
        const state = await stubState(page);
        return {
          playing,
          errorVisible,
          liveStreams: state.liveStreams,
          busyRejections: state.busyRejections,
          maxLiveStreams: state.maxLiveStreams,
        };
      },
      { timeout: 15_000 }
    )
    .toEqual({
      playing: true,
      errorVisible: false,
      liveStreams: 1,
      busyRejections: 0,
      maxLiveStreams: 1,
    });
}

async function expectMessage(page: Page, message: string) {
  await expect(scannerDialog(page).getByRole("alert")).toContainText(message);
  await expect(page.getByText(message)).toHaveCount(1);
  await expect.poll(async () => (await stubState(page)).liveTracks).toBe(0);
}

test.describe("scanner camera", () => {
  test.describe.configure({ timeout: 120_000 });
  test.use({ viewport: { width: 1280, height: 800 } });

  test.beforeEach(async ({ page }) => {
    await page.addInitScript(installCameraStub, CAMERAS);
    await login(page);
    const installed = await page.evaluate(() => window.__hbCameraStub?.installed ?? "missing");
    expect(installed, "mediaDevices stub did not install").not.toBe("failed");
  });

  test("header scan plays one stream, releases it, and reopens cleanly", async ({ page }) => {
    await openScannerButton(page);
    await expect(scannerDialog(page).getByRole("combobox")).toContainText(CAMERAS.backLabel);
    await expectSingleLivePreview(page);

    const opened = await stubState(page);
    expect(opened.acquisitions.map(item => item.deviceId)).toEqual([null, CAMERAS.backId]);
    expect(opened.acquisitions.every(item => item.liveBefore === 0)).toBe(true);

    await closeScanner(page);
    await expect.poll(async () => (await stubState(page)).liveTracks).toBe(0);

    await openScannerButton(page);
    await expectSingleLivePreview(page);
    const reopened = await stubState(page);
    expect(reopened.liveStreams).toBe(1);
    expect(reopened.maxLiveStreams).toBe(1);
    expect(reopened.acquisitions.at(-1)?.liveBefore).toBe(0);
  });

  test("switching cameras stops the previous stream before the next acquisition", async ({ page }) => {
    await openScannerButton(page);
    await expectSingleLivePreview(page);

    await scannerDialog(page).getByRole("combobox").click();
    await page.getByRole("option", { name: CAMERAS.frontLabel, exact: true }).click();

    await expect(scannerDialog(page).getByRole("combobox")).toContainText(CAMERAS.frontLabel);
    await expectSingleLivePreview(page);

    const state = await stubState(page);
    expect(state.acquisitions.at(-1)).toEqual({ deviceId: CAMERAS.frontId, liveBefore: 0 });
    expect(state.busyRejections).toBe(0);
    expect(state.liveStreams).toBe(1);
  });

  test("permission denial stays inside the scanner dialog", async ({ page }) => {
    await page.evaluate(() => window.__hbCameraStub?.setMode("deny"));
    await openScannerButton(page);
    await expectMessage(page, PERMISSION_DENIED);
    await expect(page.locator("[data-sonner-toast]")).toHaveCount(0);
  });

  test("missing mediaDevices shows the unsupported message", async ({ page }) => {
    await page.evaluate(() => window.__hbCameraStub?.hideMediaDevices());
    await openScannerButton(page);
    await expectMessage(page, UNSUPPORTED);
  });

  test("an empty video device list shows the no-sources message", async ({ page }) => {
    await page.evaluate(() => window.__hbCameraStub?.setMode("no-devices"));
    await openScannerButton(page);
    await expectMessage(page, NO_SOURCES);
  });

  test("sidebar scanner entry uses the same single-owner path", async ({ page }) => {
    await page.evaluate(key => {
      const raw = localStorage.getItem(key);
      const current = raw ? (JSON.parse(raw) as Record<string, unknown>) : {};
      current.displayLegacyHeader = true;
      localStorage.setItem(key, JSON.stringify(current));
    }, PREFERENCES_KEY);
    await page.reload();
    await expect(page).toHaveURL(/\/home$/);
    await expect(page.getByRole("button", { name: "Scanner", exact: true })).toBeVisible();
    await openScannerButton(page);
    await expectSingleLivePreview(page);
    await closeScanner(page);
    await expect.poll(async () => (await stubState(page)).liveTracks).toBe(0);
  });

  test("quick menu scanner entry uses the same single-owner path", async ({ page }) => {
    await page.getByRole("heading", { name: "Quick Statistics" }).click();
    await page.keyboard.down("Control");
    await page.keyboard.press("Backquote");
    await page.keyboard.up("Control");
    await expect(page.getByPlaceholder("Use the number keys to quickly select an action.")).toBeVisible();
    await page.getByRole("option", { name: "Scanner", exact: true }).click();
    await expect(scannerDialog(page)).toBeVisible();
    await expectSingleLivePreview(page);
  });

  test("restores the saved camera and writes the next choice", async ({ page }) => {
    await page.evaluate(({ key, deviceId }) => localStorage.setItem(key, deviceId), {
      key: LAST_USED_DEVICE_ID_KEY,
      deviceId: CAMERAS.frontId,
    });
    await openScannerButton(page);
    await expect(scannerDialog(page).getByRole("combobox")).toContainText(CAMERAS.frontLabel);
    await expectSingleLivePreview(page);
    expect((await stubState(page)).acquisitions.at(-1)?.deviceId).toBe(CAMERAS.frontId);

    await scannerDialog(page).getByRole("combobox").click();
    await page.getByRole("option", { name: CAMERAS.backLabel, exact: true }).click();
    await expect(scannerDialog(page).getByRole("combobox")).toContainText(CAMERAS.backLabel);
    await expectSingleLivePreview(page);

    await closeScanner(page);
    await openScannerButton(page);
    await expect(scannerDialog(page).getByRole("combobox")).toContainText(CAMERAS.backLabel);
    await expectSingleLivePreview(page);
    const state = await stubState(page);
    expect(state.acquisitions.at(-1)).toEqual({ deviceId: CAMERAS.backId, liveBefore: 0 });
    expect(state.maxLiveStreams).toBe(1);
  });

  test("a QR payload navigates and releases the camera", async ({ page }) => {
    // Use a route that doesn't redirect: /items forwards to /search, so polling for it only
    // passed when the poll happened to land before the redirect finished.
    const target = `${new URL(page.url()).origin}/locations`;
    await page.evaluate(modules => window.__hbCameraStub?.setQr(modules), qrModules(target));
    await page.getByRole("button", { name: "Scanner", exact: true }).click();
    await expect.poll(() => page.evaluate(() => location.pathname), { timeout: 20_000 }).toBe("/locations");
    await expect(scannerDialog(page)).toBeHidden();
    await expect.poll(async () => (await stubState(page)).liveTracks).toBe(0);
    await expect.poll(async () => (await stubState(page)).busyRejections).toBe(0);
  });

  test("a camera switch while the video starts leaves one decoder, stopped on close", async ({ page }) => {
    // Each ZXing decode loop draws the video onto a canvas and then schedules
    // its next iteration with setTimeout. One loop has at most one such timer
    // pending; the most pending at once is the number of running loops.
    // While delayPlaying is set, the video's "playing" event is delivered
    // late, so the first camera session is superseded while ZXing waits.
    await page.addInitScript(() => {
      const probe = { draws: 0, pending: 0, loops: 0, afterDraw: false, delayPlaying: false };
      (window as unknown as { __hbDecodeProbe: typeof probe }).__hbDecodeProbe = probe;
      const drawImage = CanvasRenderingContext2D.prototype.drawImage;
      CanvasRenderingContext2D.prototype.drawImage = function (this: CanvasRenderingContext2D, ...args: unknown[]) {
        if (args[0] instanceof HTMLVideoElement) {
          probe.draws += 1;
          probe.afterDraw = true;
        }
        return (drawImage as (...a: unknown[]) => void).apply(this, args);
      } as typeof drawImage;
      const setTimeoutOrig = window.setTimeout;
      window.setTimeout = function (handler: TimerHandler, timeout?: number, ...rest: unknown[]) {
        if (probe.afterDraw && typeof handler === "function") {
          probe.afterDraw = false;
          probe.pending += 1;
          probe.loops = Math.max(probe.loops, probe.pending);
          const next = handler as (...a: unknown[]) => unknown;
          return setTimeoutOrig(
            function (this: unknown, ...a: unknown[]) {
              probe.pending -= 1;
              return next.apply(this, a);
            },
            timeout,
            ...rest
          );
        }
        return setTimeoutOrig(handler, timeout, ...rest);
      } as typeof window.setTimeout;
      const addEventListener = EventTarget.prototype.addEventListener;
      EventTarget.prototype.addEventListener = function (
        this: EventTarget,
        type: string,
        listener: EventListenerOrEventListenerObject | null,
        options?: boolean | AddEventListenerOptions
      ) {
        if (type === "playing" && this instanceof HTMLVideoElement && typeof listener === "function") {
          const late = function (this: unknown, event: Event) {
            if (probe.delayPlaying) setTimeoutOrig(() => listener.call(this, event), 1500);
            else listener.call(this, event);
          };
          return addEventListener.call(this, type, late, options);
        }
        return addEventListener.call(this, type, listener, options);
      };
    });
    await page.reload();
    await expect(page.getByRole("heading", { name: "Quick Statistics" })).toBeVisible();

    type Probe = { draws: number; pending: number; loops: number; afterDraw: boolean; delayPlaying: boolean };
    // Decode attempts and running decode loops during 2 s.
    const measure = async () => {
      await page.evaluate(() => {
        const p = (window as unknown as { __hbDecodeProbe: Probe }).__hbDecodeProbe;
        p.draws = 0;
        p.loops = p.pending;
      });
      await page.waitForTimeout(2000);
      return page.evaluate(() => {
        const p = (window as unknown as { __hbDecodeProbe: Probe }).__hbDecodeProbe;
        return { draws: p.draws, loops: p.loops };
      });
    };
    const setDelay = (on: boolean) =>
      page.evaluate(value => {
        (window as unknown as { __hbDecodeProbe: Probe }).__hbDecodeProbe.delayPlaying = value;
      }, on);

    // An undisturbed session runs one loop.
    await openScannerButton(page);
    await expectSingleLivePreview(page);
    const single = await measure();
    expect(single.draws).toBeGreaterThan(0);
    expect(single.loops).toBe(1);
    await closeScanner(page);
    expect((await measure()).draws).toBe(0);

    // Switch cameras while the first one waits for "playing".
    await setDelay(true);
    await openScannerButton(page);
    await scannerDialog(page).getByRole("combobox").click();
    await page.getByRole("option", { name: CAMERAS.frontLabel, exact: true }).click();
    await page.waitForTimeout(3000); // both late "playing" callbacks have run
    await setDelay(false);
    await expectSingleLivePreview(page);
    const switched = await measure();
    expect(switched.draws).toBeGreaterThan(0);
    expect(switched.loops).toBe(1);

    await closeScanner(page);
    await expect.poll(async () => (await stubState(page)).liveTracks).toBe(0);
    expect((await measure()).draws).toBe(0);
  });
});
