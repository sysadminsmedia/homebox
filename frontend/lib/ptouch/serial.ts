/** The byte pipe to the printer, over the Web Serial API. */
export interface Link {
  write(data: Uint8Array): Promise<void>;
  /** Resolves to null if nothing arrives in time. Rejects if the port drops. */
  read(timeoutMs: number): Promise<Uint8Array | null>;
  close(): Promise<void>;
}

// The parts of Web Serial used here; TypeScript's DOM library does not declare it.
export interface SerialPortLike {
  readable: ReadableStream<Uint8Array> | null;
  writable: WritableStream<Uint8Array> | null;
  open(options: { baudRate: number }): Promise<void>;
  close(): Promise<void>;
  forget?(): Promise<void>;
}

interface SerialLike {
  getPorts(): Promise<SerialPortLike[]>;
  requestPort(): Promise<SerialPortLike>;
}

const WRITE_TIMEOUT_MS = 30_000;

function serialApi(): SerialLike | undefined {
  return (globalThis.navigator as (Navigator & { serial?: SerialLike }) | undefined)?.serial;
}

export const serialSupported = () => !!serialApi();

/**
 * The port to print to: the one already permitted, if there is exactly one,
 * else whichever the user picks. Call from a click handler; the browser only
 * shows its port chooser in response to one.
 *
 * The chooser is not filtered to Bluetooth services: on macOS the printer can
 * appear only as a plain serial port (cu.PT-D610BT...).
 */
export async function choosePort(): Promise<SerialPortLike> {
  const serial = serialApi()!;
  const permitted = await serial.getPorts();
  return permitted.length === 1 ? permitted[0]! : serial.requestPort();
}

export async function openLink(port: SerialPortLike): Promise<Link> {
  // Bluetooth ignores the baud rate, but open() requires one.
  await port.open({ baudRate: 9600 });
  const reader = port.readable!.getReader();
  const writer = port.writable!.getWriter();
  // A read that timed out is still waiting; the next call picks it up.
  let pending: Promise<ReadableStreamReadResult<Uint8Array>> | undefined;

  async function within<T>(promise: Promise<T>, ms: number): Promise<T | null> {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const late = new Promise<null>(resolve => {
      timer = setTimeout(() => resolve(null), ms);
    });
    try {
      return await Promise.race([promise, late]);
    } finally {
      clearTimeout(timer);
    }
  }

  return {
    async write(data) {
      const written = await within(
        writer.write(data).then(() => true),
        WRITE_TIMEOUT_MS
      );
      if (!written) throw new Error("Writing to the printer timed out");
    },
    async read(timeoutMs) {
      pending ??= reader.read();
      const result = await within(pending, timeoutMs);
      if (!result) return null;
      pending = undefined;
      if (result.done) throw new Error("The serial port closed");
      return result.value;
    },
    async close() {
      // Each step may fail on a dropped connection; still try the rest.
      await reader.cancel().catch(() => {});
      reader.releaseLock();
      await within(
        writer.abort().catch(() => {}),
        1000
      );
      writer.releaseLock();
      await port.close().catch(() => {});
    },
  };
}
