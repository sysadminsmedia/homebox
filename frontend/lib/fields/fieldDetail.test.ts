import { describe, expect, test } from "vitest";
import { fieldDetail, fieldText } from "./fieldDetail";

const labels = { yes: "Yes", no: "No" };
const base = { name: "f", type: "text", textValue: "", numberValue: 0, booleanValue: false };

describe("fieldText", () => {
  test("text fields show the text", () => {
    expect(fieldText({ ...base, textValue: "hello" }, labels)).toBe("hello");
  });

  test("number fields show the number", () => {
    expect(fieldText({ ...base, type: "number", numberValue: 42 }, labels)).toBe("42");
  });

  test("a number field with no number shows its text copy", () => {
    expect(fieldText({ ...base, type: "number", textValue: "12.5" }, labels)).toBe("12.5");
  });

  test("a zero number with no text shows 0", () => {
    expect(fieldText({ ...base, type: "number" }, labels)).toBe("0");
  });

  test("boolean fields show yes or no", () => {
    expect(fieldText({ ...base, type: "boolean", booleanValue: true }, labels)).toBe("Yes");
    expect(fieldText({ ...base, type: "boolean" }, labels)).toBe("No");
  });

  test("a time field shows its text", () => {
    expect(fieldText({ ...base, type: "time", textValue: "2026-12-12" }, labels)).toBe("2026-12-12");
  });
});

describe("fieldDetail", () => {
  test("keeps the name", () => {
    expect(fieldDetail({ ...base, name: "Width", type: "number", numberValue: 3 }, labels)).toEqual({
      name: "Width",
      text: "3",
    });
  });
});
