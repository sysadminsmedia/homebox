import { onScopeDispose, ref, shallowRef } from "vue";

export type CameraStatus =
  "idle" | "starting" | "live" | "interrupted" | "denied" | "unsupported" | "no-camera" | "error";

/** A rear-camera stream kept open between shots. */
export function useCameraCapture() {
  const video = shallowRef<HTMLVideoElement | null>(null);
  const status = ref<CameraStatus>("idle");
  let stream: MediaStream | null = null;
  /** Makes a stream that arrives after it stopped being wanted get closed at once. */
  let generation = 0;
  let wanted = false;

  function release() {
    generation++;
    stream?.getTracks().forEach(track => track.stop());
    stream = null;
    if (video.value) video.value.srcObject = null;
  }

  async function open() {
    release();
    const current = generation;

    if (!globalThis.navigator?.mediaDevices?.getUserMedia) {
      status.value = "unsupported";
      return;
    }

    status.value = "starting";
    try {
      const acquired = await navigator.mediaDevices.getUserMedia({
        video: { facingMode: { ideal: "environment" }, width: { ideal: 1920 }, height: { ideal: 1440 } },
        audio: false,
      });
      if (current !== generation || !video.value) {
        acquired.getTracks().forEach(track => track.stop());
        return;
      }

      stream = acquired;
      const track = acquired.getVideoTracks()[0]!;
      // iOS mutes rather than ends the track when something else takes the camera.
      track.onmute = () => current === generation && (status.value = "interrupted");
      track.onunmute = () => current === generation && (status.value = "live");
      track.onended = () => current === generation && (status.value = "error");

      video.value.srcObject = acquired;
      await video.value.play();
      if (current === generation) status.value = track.muted ? "interrupted" : "live";
    } catch (error) {
      if (current !== generation) return;
      console.warn("camera unavailable", error);
      release();
      const name = (error as { name?: string }).name;
      if (name === "NotAllowedError" || name === "SecurityError") status.value = "denied";
      else if (name === "NotFoundError" || name === "OverconstrainedError") status.value = "no-camera";
      else status.value = "error";
    }
  }

  function start() {
    wanted = true;
    return open();
  }

  function stop() {
    wanted = false;
    release();
    status.value = "idle";
  }

  /** The current frame as a JPEG, or null when there is none to be had. */
  function capture(): Promise<File> | null {
    const element = video.value;
    const track = stream?.getVideoTracks()[0];
    if (!element || !track || track.readyState !== "live" || track.muted) return null;
    if (element.readyState < 2 || !element.videoWidth) return null;

    const canvas = document.createElement("canvas");
    canvas.width = element.videoWidth;
    canvas.height = element.videoHeight;
    const context = canvas.getContext("2d");
    if (!context) return null;
    context.drawImage(element, 0, 0);

    return new Promise((resolve, reject) => {
      canvas.toBlob(
        blob => {
          canvas.width = canvas.height = 0;
          if (!blob) return reject(new Error("could not encode the photo"));
          resolve(new File([blob], `quick-add-${Date.now()}.jpg`, { type: "image/jpeg" }));
        },
        "image/jpeg",
        0.9
      );
    });
  }

  // Phones take the camera from a hidden page; give it up and get it back.
  function onVisibility() {
    if (!wanted) return;
    if (document.visibilityState === "hidden") {
      release();
      status.value = "idle";
    } else {
      void open();
    }
  }
  globalThis.document?.addEventListener("visibilitychange", onVisibility);

  onScopeDispose(() => {
    globalThis.document?.removeEventListener("visibilitychange", onVisibility);
    stop();
  });

  return { video, status, start, stop, capture };
}
