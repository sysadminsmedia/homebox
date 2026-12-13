import type { AnyDetail } from "~~/components/global/DetailsSection/types";

type FieldLike = {
  name: string;
  type: string;
  textValue: string;
  numberValue: number;
  booleanValue: boolean;
};

/**
 * The text a custom field shows in a details list. The pages used to show only
 * the text value, so number and yes/no fields looked empty. The API sends no
 * time value for an entity's fields, so a time field still shows its text.
 */
export function fieldText(field: FieldLike, labels: { yes: string; no: string }): string {
  switch (field.type) {
    case "number":
      return numberText(field);
    case "boolean":
      return field.booleanValue ? labels.yes : labels.no;
    default:
      return field.textValue;
  }
}

// A number field shows its number. A text copy wins when the number is zero (written by tools that cannot set the
// number), or when it is the same number with a fraction the whole-number field cannot hold ("12.5" beside 12).
function numberText(field: FieldLike): string {
  const text = field.textValue.trim();
  if (text !== "" && (field.numberValue === 0 || Math.trunc(Number(text)) === field.numberValue)) {
    return field.textValue;
  }
  return String(field.numberValue);
}

/**
 * What an editor's text box shows for a field: the value the details list shows, except yes/no, which is a checkbox,
 * and a number field with no number keeps its text as typed, so clearing the box leaves it empty instead of "0".
 */
export function fieldEditText(field: FieldLike): string {
  return field.type === "number" && field.numberValue !== 0 ? numberText(field) : field.textValue;
}

/**
 * Applies text typed in an editor: a number field also gets its whole number, so the pages that read the number agree.
 * A number the backend's integer could not hold stays only as text.
 */
export function setFieldText(field: FieldLike, text: string): void {
  field.textValue = text;
  if (field.type === "number") {
    const n = Math.trunc(Number(text));
    field.numberValue = text.trim() !== "" && Number.isSafeInteger(n) ? n : 0;
  }
}

export function fieldDetail(field: FieldLike, labels: { yes: string; no: string }): AnyDetail {
  return { name: field.name, text: fieldText(field, labels) };
}
