import { describe, expect, test, vi } from "vitest";
import { canShareFiles, shareFile } from "./share";

const file = new File(["x"], "label.png", { type: "image/png" });
const nav = (share: () => Promise<void> = async () => {}, canShare = () => true) => ({
  share: vi.fn(share),
  canShare: vi.fn(canShare),
});
const rejects = (name: string) => () => Promise.reject(new DOMException("no", name));

describe("canShareFiles", () => {
  test("is true when the browser accepts the files", () => {
    const fake = nav();
    expect(canShareFiles([file], fake)).toBe(true);
    expect(fake.canShare).toHaveBeenCalledWith({ files: [file] });
  });

  test("is false without the API, on refusal, or when canShare throws", () => {
    expect(canShareFiles([file], {})).toBe(false);
    expect(canShareFiles([file], { share: nav().share })).toBe(false);
    expect(canShareFiles([file], undefined)).toBe(false);
    expect(
      canShareFiles(
        [file],
        nav(undefined, () => false)
      )
    ).toBe(false);
    expect(
      canShareFiles(
        [file],
        nav(undefined, () => {
          throw new TypeError("bad");
        })
      )
    ).toBe(false);
  });
});

describe("shareFile", () => {
  test("shares the file with its title", async () => {
    const fake = nav();
    await expect(shareFile(file, "Drill", fake)).resolves.toBe("shared");
    expect(fake.share).toHaveBeenCalledWith({ files: [file], title: "Drill" });
  });

  test.each([
    ["AbortError", "cancelled"],
    ["InvalidStateError", "cancelled"],
    ["NotAllowedError", "blocked"],
    ["DataError", "unsupported"],
  ])("maps %s to %s", async (name, outcome) => {
    await expect(shareFile(file, "t", nav(rejects(name)))).resolves.toBe(outcome);
  });

  test("reports unsupported without calling share", async () => {
    const fake = nav(undefined, () => false);
    await expect(shareFile(file, "t", fake)).resolves.toBe("unsupported");
    expect(fake.share).not.toHaveBeenCalled();
  });
});
