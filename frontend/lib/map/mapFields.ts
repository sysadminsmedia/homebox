// The map lives in custom fields on locations, as the FamiLAB companion app writes them:
// a map is a location with a size (layout_width, layout_height); a rack is a location inside it
// with a box (layout_x, layout_y, layout_w, layout_h) and an optional turn (layout_rotate, degrees).
// Numbers are also written as text, because only the text is shown in the item pages,
// so a number field with no number is read from its text.

export const MAP_SIZE = { width: "layout_width", height: "layout_height" } as const;
export const RACK_BOX = { x: "layout_x", y: "layout_y", w: "layout_w", h: "layout_h" } as const;
export const RACK_TURN = { rotate: "layout_rotate" } as const;

export type FieldValue = {
  name: string;
  type: string;
  textValue: string;
  numberValue: number;
};

export type HasFields = { fields?: FieldValue[] | null };

export type MapSize = { width: number; height: number };
export type RackBox = { x: number; y: number; w: number; h: number; rotate: number };

/** The number in a field called `name`, or null when there is none. */
export function fieldNumber(entity: HasFields, name: string): number | null {
  const field = (entity.fields ?? []).find(f => f.name === name);
  if (!field) {
    return null;
  }
  const text = field.textValue?.trim();
  if (field.type === "number" && field.numberValue !== 0) {
    // The editors keep a fraction as text beside its whole number ("13.5" beside 13): the text is the value.
    const typed = Number(text);
    return text && Number.isFinite(typed) && Math.trunc(typed) === field.numberValue ? typed : field.numberValue;
  }
  if (text) {
    const n = Number(text);
    return Number.isFinite(n) ? n : null;
  }
  return field.type === "number" ? field.numberValue : null;
}

/** A map's size, or null when the location has no (positive) width and height. */
export function mapSizeOf(entity: HasFields): MapSize | null {
  const width = fieldNumber(entity, MAP_SIZE.width);
  const height = fieldNumber(entity, MAP_SIZE.height);
  if (width === null || height === null || width <= 0 || height <= 0) {
    return null;
  }
  return { width, height };
}

/** A rack's box on the map, or null when it has no (positive) size. A turn is 0 when it has none. */
export function rackBoxOf(entity: HasFields): RackBox | null {
  const x = fieldNumber(entity, RACK_BOX.x);
  const y = fieldNumber(entity, RACK_BOX.y);
  const w = fieldNumber(entity, RACK_BOX.w);
  const h = fieldNumber(entity, RACK_BOX.h);
  if (x === null || y === null || w === null || h === null || w <= 0 || h <= 0) {
    return null;
  }
  return { x, y, w, h, rotate: fieldNumber(entity, RACK_TURN.rotate) ?? 0 };
}

/** The SVG transform that turns a box about its middle; empty when it is not turned. */
export function turnTransform(box: RackBox): string {
  if (!box.rotate) {
    return "";
  }
  return `rotate(${box.rotate} ${box.x + box.w / 2} ${box.y + box.h / 2})`;
}
