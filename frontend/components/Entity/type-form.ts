import type {
  EntityTemplateSummary,
  EntityTypeCapabilities,
  EntityTypeCreate,
  EntityTypeFieldData,
  EntityTypeSummary,
} from "~~/lib/api/types/data-contracts";
import { capabilitiesOf, defaultCapabilities } from "~/lib/entities";

type FieldRow = Omit<EntityTypeFieldData, "id"> & { id: string | null; key: number };

export type EntityTypeForm = {
  name: string;
  icon: string;
  color: string;
  template: EntityTemplateSummary | null;
  capabilities: EntityTypeCapabilities;
  fields: FieldRow[];
};

let nextKey = 0;

export function newFieldRow(field?: EntityTypeFieldData): FieldRow {
  return {
    name: field?.name ?? "",
    type: field?.type ?? "text",
    required: field?.required ?? false,
    defaultValue: field?.defaultValue ?? "",
    id: field?.id ?? null,
    key: nextKey++,
  };
}

export function newTypeForm(et?: EntityTypeSummary): EntityTypeForm {
  return {
    name: et?.name ?? "",
    icon: et?.icon ?? "",
    color: et?.color ?? "",
    template: et?.defaultTemplate ?? null,
    capabilities: et ? { ...capabilitiesOf(et) } : defaultCapabilities(false),
    fields: (et?.fields ?? []).map(f => newFieldRow(f)),
  };
}

export function typeFormPayload(form: EntityTypeForm): EntityTypeCreate {
  return {
    name: form.name,
    icon: form.icon,
    color: form.color,
    capabilities: form.capabilities,
    fields: form.fields.map(({ key: _key, ...field }) => field),
    ...(form.template?.id ? { defaultTemplateId: form.template.id } : {}),
  } as EntityTypeCreate;
}
