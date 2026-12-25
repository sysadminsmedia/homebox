/**
 * One camera and decode loop at a time for the scanner dialog. Opening a camera
 * and attaching it are both slow, so anything overtaken by a later start or a
 * stop is shut down instead of being left running.
 */
import { acquireStream } from "./stream";

export interface StreamReader<Args extends unknown[]> {
  decodeFromStream(stream: MediaStream, video: HTMLVideoElement, callback: (...args: Args) => void): Promise<unknown>;
  reset(): void;
}

export function createScanSession<A, B = undefined>(
  createReader: () => StreamReader<[A, B?]>,
  media?: Pick<MediaDevices, "getUserMedia">
) {
  let session = 0;
  let reader: StreamReader<[A, B?]> | null = null;

  function stop() {
    session++;
    reader?.reset();
    reader = null;
  }

  /** Resolves false if a later start or a stop took over. */
  async function start(
    constraints: MediaStreamConstraints,
    video: HTMLVideoElement,
    onDecode: (result: A, error?: B) => void
  ): Promise<boolean> {
    stop();
    const mine = session;
    const isCurrent = () => session === mine;
    try {
      const stream = await acquireStream(constraints, isCurrent, media);
      if (!stream) return false;
      // A reader each time: zxing keeps its stop flags on the instance.
      const next = createReader();
      reader = next;
      await next.decodeFromStream(stream, video, (...args) => {
        if (isCurrent()) onDecode(...args);
      });
      // zxing leaves its "playing" listener behind, so an abandoned attach can
      // still finish and start decoding when a later camera plays.
      if (!isCurrent()) next.reset();
      return isCurrent();
    } catch (error) {
      if (!isCurrent()) return false;
      stop();
      throw error;
    }
  }

  return { start, stop };
}
