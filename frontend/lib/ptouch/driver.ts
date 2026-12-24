import type { Link } from "./usb";

export type FailKind = "no_reply" | "unexpected_model" | "printer" | "wrong_tape" | "unconfirmed" | "disconnected";

/** What the print sequence wants next; see ptouch-wasm/src/session.rs. */
export type Action =
  | { type: "send"; data: Uint8Array }
  | { type: "read"; timeoutMs: number }
  | { type: "connected"; tapeMm: number }
  | { type: "printed" }
  | { type: "failed"; kind: FailKind; message: string };

export interface Session {
  jobStarted(): boolean;
  connect(now: number): Action;
  /** A batch is one printer job; `last` ends it. */
  print(rgba: Uint8Array, width: number, height: number, tapeMm: number, last: boolean, now: number): Action;
  /** Closes a job left open, which pushes out and cuts its last label. */
  finish(now: number): Action;
  sent(now: number): Action;
  data(bytes: Uint8Array, now: number): Action;
  timeout(now: number): Action;
}

export interface LabelImage {
  rgba: Uint8Array;
  width: number;
  height: number;
}

export class PtouchError extends Error {
  /** Labels the printer confirmed before this failure. */
  printed = 0;
  /** Bytes that crossed the port, to tell a silent printer from a garbled one. */
  sent = 0;
  received = 0;
  /** For a tape mismatch found on connecting: what is loaded, 0 for none. */
  loadedMm?: number;

  constructor(
    readonly kind: FailKind,
    message: string
  ) {
    super(message);
    this.name = "PtouchError";
  }
}

type Finished = Extract<Action, { type: "connected" | "printed" }>;

const clock = () => performance.now();

/** Carry out actions until the session is connected, printed or failed. */
export async function drive(link: Link, session: Session, first: Action): Promise<Finished> {
  let action = first;
  for (;;) {
    switch (action.type) {
      case "send": {
        await guard(session, link.write(action.data));
        action = session.sent(clock());
        break;
      }
      case "read": {
        const received = await guard(session, link.read(action.timeoutMs));
        action = received ? session.data(received, clock()) : session.timeout(clock());
        break;
      }
      case "failed":
        throw new PtouchError(action.kind, action.message);
      default:
        return action;
    }
  }
}

/** Turn a dropped connection into the right error for how far the label got. */
async function guard<T>(session: Session, io: Promise<T>): Promise<T> {
  try {
    return await io;
  } catch (error) {
    throw new PtouchError(session.jobStarted() ? "unconfirmed" : "disconnected", String(error));
  }
}

export interface Batch {
  open(): Promise<Link>;
  session: Session;
  /** Each is rendered just before it prints. */
  labels: Array<() => Promise<LabelImage>>;
  tapeMm: number;
  onProgress?: (printed: number, total: number) => void;
  /** Stops before the next label; a label being printed cannot be recalled. */
  signal?: AbortSignal;
}

function counted(link: Link, bytes: { sent: number; received: number }): Link {
  return {
    async write(data) {
      await link.write(data);
      bytes.sent += data.length;
    },
    async read(timeoutMs) {
      const data = await link.read(timeoutMs);
      bytes.received += data?.length ?? 0;
      return data;
    },
    close: () => link.close(),
  };
}

export async function printBatch(batch: Batch): Promise<{ printed: number; cancelled: boolean }> {
  const { session, labels, tapeMm, signal } = batch;
  let printed = 0;
  if (signal?.aborted) return { printed, cancelled: true };

  let link: Link;
  try {
    link = await batch.open();
  } catch (error) {
    throw new PtouchError("disconnected", String(error));
  }

  const bytes = { sent: 0, received: 0 };
  link = counted(link, bytes);

  // Cancelled or a label would not render: the printer is fine, but holds the
  // last label until the job is closed.
  const finish = () => drive(link, session, session.finish(clock()));
  const cancel = async () => {
    await finish();
    return { printed, cancelled: true };
  };

  try {
    const connected = await drive(link, session, session.connect(clock()));
    if (connected.type === "connected" && connected.tapeMm !== tapeMm) {
      const error = new PtouchError("wrong_tape", "The wrong tape is loaded");
      error.loadedMm = connected.tapeMm;
      throw error;
    }
    for (const [index, label] of labels.entries()) {
      if (signal?.aborted) return await cancel();
      const image = await label();
      if (signal?.aborted) return await cancel();
      const last = index === labels.length - 1;
      await drive(link, session, session.print(image.rgba, image.width, image.height, tapeMm, last, clock()));
      printed++;
      batch.onProgress?.(printed, labels.length);
    }
    return { printed, cancelled: false };
  } catch (error) {
    if (error instanceof PtouchError) Object.assign(error, bytes, { printed });
    else await finish().catch(() => {});
    throw error;
  } finally {
    await link.close();
  }
}
