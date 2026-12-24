import { describe, expect, it, vi } from "vitest";

import { drive, printBatch, PtouchError, type Action, type Session } from "./driver";
import type { Link } from "./usb";

const bytes = (...b: number[]) => new Uint8Array(b);
const send: Action = { type: "send", data: bytes(1) };
const read: Action = { type: "read", timeoutMs: 100 };
const connected: Action = { type: "connected", tapeMm: 12 };
const printed: Action = { type: "printed" };
const image = async () => ({ rgba: bytes(0, 0, 0, 255), width: 1, height: 1 });

function fakeLink(over: Partial<Link> = {}) {
  return {
    write: vi.fn(async () => {}),
    read: vi.fn(async (): Promise<Uint8Array | null> => bytes(9)),
    close: vi.fn(async () => {}),
    ...over,
  };
}

/** A session that replays scripted actions, whatever it is told. */
function fakeSession(script: Action[]) {
  let jobStarted = false;
  const next = () => {
    const action = script.shift();
    if (!action) throw new Error("script ran out");
    return action;
  };
  return {
    jobStarted: () => jobStarted,
    connect: vi.fn(() => next()),
    print: vi.fn(() => {
      jobStarted = false;
      return next();
    }),
    sent: vi.fn(() => {
      jobStarted = true;
      return next();
    }),
    data: vi.fn(() => next()),
    timeout: vi.fn(() => next()),
    finish: vi.fn(() => printed),
  } satisfies Session;
}

describe("drive", () => {
  it("sends then reads until done", async () => {
    const link = fakeLink();
    const session = fakeSession([read, printed]);
    await expect(drive(link, session, send)).resolves.toEqual(printed);
    expect(link.write).toHaveBeenCalledWith(bytes(1));
    expect(session.data).toHaveBeenCalledWith(bytes(9), expect.any(Number));
  });

  it("reports a read timeout to the session", async () => {
    const session = fakeSession([printed]);
    await drive(fakeLink({ read: async () => null }), session, read);
    expect(session.timeout).toHaveBeenCalled();
  });

  it("throws the session's failure", async () => {
    const failed: Action = {
      type: "failed",
      kind: "printer",
      message: "Cover open",
    };
    await expect(drive(fakeLink(), fakeSession([]), failed)).rejects.toMatchObject({
      kind: "printer",
      message: "Cover open",
    });
  });

  it("calls a drop after sending unconfirmed", async () => {
    const link = fakeLink({
      read: async () => {
        throw new Error("gone");
      },
    });
    await expect(drive(link, fakeSession([read]), send)).rejects.toMatchObject({
      kind: "unconfirmed",
    });
  });

  it("calls a drop before sending disconnected", async () => {
    const link = fakeLink({
      write: async () => {
        throw new Error("gone");
      },
    });
    await expect(drive(link, fakeSession([]), send)).rejects.toMatchObject({
      kind: "disconnected",
    });
  });
});

describe("printBatch", () => {
  const run = (session: Session, link: Link, over: Partial<Parameters<typeof printBatch>[0]> = {}) =>
    printBatch({
      open: async () => link,
      session,
      labels: [image, image],
      tapeMm: 12,
      ...over,
    });

  it("connects once, prints every label and closes the port", async () => {
    const link = fakeLink();
    const session = fakeSession([connected, printed, printed]);
    const onProgress = vi.fn();
    await expect(run(session, link, { onProgress })).resolves.toEqual({
      printed: 2,
      cancelled: false,
    });
    expect(session.connect).toHaveBeenCalledTimes(1);
    expect(onProgress.mock.calls).toEqual([
      [1, 2],
      [2, 2],
    ]);
    expect(link.close).toHaveBeenCalledTimes(1);
  });

  it("stops before the next label when aborted", async () => {
    const abort = new AbortController();
    const session = fakeSession([connected, printed]);
    const result = await run(session, fakeLink(), {
      signal: abort.signal,
      onProgress: () => abort.abort(),
    });
    expect(result).toEqual({ printed: 1, cancelled: true });
    expect(session.print).toHaveBeenCalledTimes(1);
  });

  it("fetches nothing when the wrong tape is loaded", async () => {
    const label = vi.fn(image);
    await expect(
      run(fakeSession([connected]), fakeLink(), {
        tapeMm: 24,
        labels: [label],
      })
    ).rejects.toMatchObject({
      kind: "wrong_tape",
      loadedMm: 12,
    });
    expect(label).not.toHaveBeenCalled();
  });

  it("says how much crossed the port before a failure", async () => {
    const failed: Action = { type: "failed", kind: "no_reply", message: "silent" };
    const session = fakeSession([send, read, failed]);
    await expect(run(session, fakeLink())).rejects.toMatchObject({ sent: 1, received: 1 });
  });

  it("closes the port after a failure and counts what printed", async () => {
    const link = fakeLink();
    const session = fakeSession([connected, printed, { type: "failed", kind: "printer", message: "Tape end" }]);
    const error = await run(session, link).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(PtouchError);
    expect(error).toMatchObject({ kind: "printer", printed: 1 });
    expect(link.close).toHaveBeenCalledTimes(1);
  });

  it("tells the session which label ends the job", async () => {
    const session = fakeSession([connected, printed, printed]);
    await run(session, fakeLink());
    expect(session.print.mock.calls.map(call => (call as unknown[])[4])).toEqual([false, true]);
    expect(session.finish).not.toHaveBeenCalled();
  });

  it("closes the job when cancelled part way", async () => {
    const abort = new AbortController();
    const session = fakeSession([connected, printed]);
    await run(session, fakeLink(), { signal: abort.signal, onProgress: () => abort.abort() });
    expect(session.finish).toHaveBeenCalledTimes(1);
  });

  it("closes the job when a label fails to render", async () => {
    const link = fakeLink();
    const session = fakeSession([connected, printed]);
    const broken = async () => {
      throw new Error("render failed");
    };
    await expect(run(session, link, { labels: [image, broken] })).rejects.toThrow("render failed");
    expect(session.finish).toHaveBeenCalledTimes(1);
    expect(link.close).toHaveBeenCalledTimes(1);
  });

  it("leaves a failed printer alone", async () => {
    const session = fakeSession([connected, printed, { type: "failed", kind: "printer", message: "Tape end" }]);
    await run(session, fakeLink()).catch(() => {});
    expect(session.finish).not.toHaveBeenCalled();
  });
});
