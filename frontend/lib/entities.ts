import type { LocationQuery } from "vue-router";
import type {
  EntityFieldData,
  EntityTypeCapabilities,
  EntityTypeFieldData,
  EntityTypeSummary,
} from "~~/lib/api/types/data-contracts";

export function entityPath(id: string, tab?: "edit" | "maintenance") {
  return tab ? `/entity/${id}/${tab}` : `/entity/${id}`;
}

// Paths match case-insensitively, some printed QR codes are all uppercase
export function legacyEntityRoute(to: { path: string; query: LocationQuery; hash: string }) {
  const path = to.path.replace(/^\/(item|location)\//i, "/entity/").replace(/\/$/, "");
  return { path, query: to.query, hash: to.hash };
}

// Same as defaultCapabilities in the backend
export function defaultCapabilities(isLocation: boolean): EntityTypeCapabilities {
  return {
    canContain: true,
    needsParent: !isLocation,
    quantity: !isLocation,
    identification: !isLocation,
    purchase: !isLocation,
    warranty: !isLocation,
    sold: !isLocation,
    maintenance: !isLocation,
  };
}

export function capabilitiesOf(type: EntityTypeSummary | null | undefined): EntityTypeCapabilities {
  return type?.capabilities ?? defaultCapabilities(!!type?.isLocation);
}

/** The types of the Create menu in order, then the others. */
export function menuFirst(types: EntityTypeSummary[]): EntityTypeSummary[] {
  const position = (type: EntityTypeSummary) => type.menuPosition ?? Infinity;
  return [...types].sort((a, b) => (position(a) === position(b) ? 0 : position(a) - position(b)));
}

/** What to create when no type was asked for. */
export function defaultType(types: EntityTypeSummary[], purpose?: "product" | "inside" | "standalone") {
  const fits = {
    product: (can: EntityTypeCapabilities) => can.identification,
    inside: (can: EntityTypeCapabilities) => can.needsParent,
    standalone: (can: EntityTypeCapabilities) => can.canContain && !can.needsParent,
  };
  const sorted = menuFirst(types);
  return (purpose && sorted.find(type => fits[purpose](capabilitiesOf(type)))) || sorted[0] || null;
}

// shift + these open the create dialogs, types take theirs in menu order
export const createTagKey = "1";
export const createMenuKeys = ["2", "3", "4", "5", "6", "7", "8", "9"];

export const fieldKinds = ["text", "number", "boolean", "time"] as const;

// Same rules as parseFieldValue in the backend
export function fitsFieldKind(kind: string, text: string): boolean {
  switch (kind) {
    case "number":
      return /^-?(0|[1-9][0-9]*)(\.[0-9]+)?$/.test(text);
    case "boolean":
      return text === "true" || text === "false";
    case "time":
      return /^\d{4}-\d{2}-\d{2}$/.test(text) && new Date(`${text}T00:00:00Z`).toJSON()?.slice(0, 10) === text;
    default:
      return true;
  }
}

function fieldText(field: EntityFieldData): string {
  if (field.textValue) return field.textValue;
  if (field.type === "number") return String(field.numberValue);
  if (field.type === "boolean") return String(field.booleanValue);
  return "";
}

/**
 * Splits values into one per definition, in order, and the free-form rest.
 * Definitions without a value get a blank one, or their default.
 */
export function splitFields(fields: EntityFieldData[], definitions: EntityTypeFieldData[], useDefaults = false) {
  const rest = [...fields];
  const defined = definitions.map(def => {
    const idx = rest.findIndex(f => f.name === def.name && fitsFieldKind(def.type, fieldText(f)));
    const match = idx === -1 ? undefined : rest.splice(idx, 1)[0]!;
    return {
      id: match?.id ?? null,
      name: def.name,
      type: def.type,
      textValue: match ? fieldText(match) : useDefaults ? def.defaultValue : "",
      numberValue: 0,
      booleanValue: false,
    } as unknown as EntityFieldData;
  });
  return { defined, freeForm: rest };
}

/** Names of defined fields that are missing a required value or have an invalid one. */
export function invalidFields(defined: EntityFieldData[], definitions: EntityTypeFieldData[]): string[] {
  return definitions
    .filter((def, i) => {
      const text = defined[i]?.textValue ?? "";
      return text === "" ? def.required && def.type !== "boolean" : !fitsFieldKind(def.type, text);
    })
    .map(def => def.name);
}
