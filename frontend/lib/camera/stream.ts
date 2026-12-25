/**
 * Opens a camera for a request that may be overtaken while the browser is still
 * answering. A stream nobody wants any more is stopped and never handed out, so
 * it cannot replace the current one or keep a camera on.
 */
export async function acquireStream(
  constraints: MediaStreamConstraints,
  isCurrent: () => boolean,
  media: Pick<MediaDevices, "getUserMedia"> = navigator.mediaDevices
): Promise<MediaStream | null> {
  const stream = await media.getUserMedia(constraints);
  if (isCurrent()) return stream;
  stream.getTracks().forEach(track => track.stop());
  return null;
}
