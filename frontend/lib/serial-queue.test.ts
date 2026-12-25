import { describe, expect, it } from "vitest";

import { createSerialQueue } from "./serial-queue";

const tick = () => new Promise(resolve => setTimeout(resolve, 1));

describe("createSerialQueue", () => {
  it("starts a task only once the previous one is done, and idle waits for all of them", async () => {
    const queue = createSerialQueue();
    const log: string[] = [];
    const task = (name: string) => async () => {
      log.push(`start ${name}`);
      await tick();
      log.push(`end ${name}`);
    };

    void queue.run(task("a"));
    void queue.run(task("b"));
    await queue.idle();

    expect(log).toEqual(["start a", "end a", "start b", "end b"]);
  });

  it("carries on after a task rejects, and passes the rejection to its caller", async () => {
    const queue = createSerialQueue();
    const failed = queue.run(async () => {
      throw new Error("offline");
    });
    const next = queue.run(async () => 2);

    await expect(failed).rejects.toThrow("offline");
    await expect(next).resolves.toBe(2);
    await expect(queue.idle()).resolves.toBeUndefined();
  });

  it("is not idle until work queued while waiting is done too", async () => {
    const queue = createSerialQueue();
    let lateDone = false;
    void queue.run(tick);
    const idle = queue.idle();
    void queue.run(async () => {
      await tick();
      lateDone = true;
    });

    await idle;
    expect(lateDone).toBe(true);
  });
});
