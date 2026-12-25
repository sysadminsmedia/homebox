/** The camera flashlight. Not in TypeScript's DOM types, and missing on many cameras. */
export function torchSupported(track: MediaStreamTrack | null | undefined): boolean {
  // A boolean in older browsers, a list of the settable values in newer ones.
  const torch = (track?.getCapabilities?.() as { torch?: boolean | boolean[] } | undefined)?.torch;
  return Array.isArray(torch) ? torch.includes(true) : torch === true;
}

export function setTorch(track: MediaStreamTrack, on: boolean): Promise<void> {
  return track.applyConstraints({ advanced: [{ torch: on } as MediaTrackConstraintSet] });
}

export function videoTrack(video: HTMLVideoElement | null | undefined): MediaStreamTrack | null {
  const stream = video?.srcObject as MediaStream | null | undefined;
  return stream?.getVideoTracks()[0] ?? null;
}
