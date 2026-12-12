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
      // A text copy, written by tools that cannot set the number, wins when the number is zero.
      return field.numberValue === 0 && field.textValue ? field.textValue : String(field.numberValue);
    case "boolean":
      return field.booleanValue ? labels.yes : labels.no;
    default:
      return field.textValue;
  }
}

export function fieldDetail(field: FieldLike, labels: { yes: string; no: string }): AnyDetail {
  return { name: field.name, text: fieldText(field, labels) };
}
