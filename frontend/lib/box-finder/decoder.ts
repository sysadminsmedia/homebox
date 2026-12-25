export interface Decoder {
  decode(video: HTMLVideoElement): Promise<string[]>;
  /** Minimum milliseconds between passes. */
  interval: number;
  dispose(): void;
}

/** A single failed frame can be bad luck; this many in a row is a broken decoder. */
const MAX_FAILURES = 3;

/**
 * Uses `primary` until it keeps failing, then `fallback` for good, so a worker
 * that dies or a browser that cannot hand it frames does not stop the scan.
 */
export function withFallback(primary: Decoder, fallback: () => Decoder): Decoder {
  let current = primary;
  let failures = 0;

  return {
    get interval() {
      return current.interval;
    },
    async decode(video) {
      try {
        const values = await current.decode(video);
        failures = 0;
        return values;
      } catch (e) {
        if (current === primary && ++failures >= MAX_FAILURES) {
          console.warn("[box-finder] switching to the fallback decoder", e);
          primary.dispose();
          current = fallback();
        }
        throw e;
      }
    },
    dispose: () => current.dispose(),
  };
}
