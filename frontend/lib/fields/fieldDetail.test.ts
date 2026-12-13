import { describe, expect, test } from "vitest";
import { fieldDetail, fieldEditText, fieldText, setFieldText } from "./fieldDetail";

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

describe("editing a field's text", () => {
  test("a number field edits its number, and the list then shows what was typed", () => {
    const f = { ...base, type: "number", textValue: "", numberValue: 42 };
    expect(fieldEditText(f)).toBe("42");
    setFieldText(f, "43");
    expect([f.numberValue, f.textValue, fieldText(f, labels)]).toEqual([43, "43", "43"]);
  });

  test("keeps a fraction as text beside its whole number", () => {
    const f = { ...base, type: "number" };
    setFieldText(f, "12.5");
    expect([f.numberValue, fieldText(f, labels), fieldEditText(f)]).toEqual([12, "12.5", "12.5"]);
  });

  test("a typed zero is a zero, and cleared text gives zero", () => {
    const f = { ...base, type: "number", textValue: "7", numberValue: 7 };
    setFieldText(f, "0");
    expect([f.numberValue, fieldText(f, labels)]).toEqual([0, "0"]);
    setFieldText(f, "");
    expect([f.numberValue, fieldText(f, labels)]).toEqual([0, "0"]);
  });

  test("text typed that is not a number keeps the text copy", () => {
    const f = { ...base, type: "number", numberValue: 9 };
    setFieldText(f, "abc");
    expect([f.numberValue, fieldText(f, labels)]).toEqual([0, "abc"]);
  });

  test("clearing the box leaves it empty, not 0, while the list still shows 0", () => {
    const f = { ...base, type: "number", textValue: "7", numberValue: 7 };
    setFieldText(f, "");
    expect([fieldEditText(f), fieldText(f, labels)]).toEqual(["", "0"]);
  });

  test("a number too big for the backend's integer stays only as text", () => {
    const f = { ...base, type: "number", textValue: "7", numberValue: 7 };
    setFieldText(f, "1e100");
    expect([f.numberValue, f.textValue]).toEqual([0, "1e100"]);
    setFieldText(f, "9007199254740993");
    expect(f.numberValue).toBe(0);
    setFieldText(f, "1000000");
    expect(f.numberValue).toBe(1000000);
  });

  test("other types change only their text", () => {
    const f = { ...base, type: "text", numberValue: 5 };
    setFieldText(f, "hi");
    expect([f.textValue, f.numberValue, fieldEditText(f)]).toEqual(["hi", 5, "hi"]);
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
