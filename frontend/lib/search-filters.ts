/** The removable filters shown above the search results. */

export type InsuredFilter = "all" | "yes" | "no";

export type Named = { id: string; name: string };

export type SearchFilterState = {
  query: string;
  image: boolean;
  locations: Named[];
  tags: Named[];
  entityTypes: Named[];
  includeArchived: boolean;
  insured: string;
  onlyWithPhoto: boolean;
  onlyWithoutPhoto: boolean;
  negateTags: boolean;
  matchAllTags: boolean;
  fields: [string, string][];
};

export type ToggleFilter = "includeArchived" | "onlyWithPhoto" | "onlyWithoutPhoto" | "negateTags" | "matchAllTags";

export type FilterChip =
  | { key: string; type: "query"; text: string }
  | { key: string; type: "image" }
  | {
      key: string;
      type: "location" | "tag" | "entityType";
      id: string;
      text: string;
    }
  | { key: string; type: "insured"; insured: "yes" | "no" }
  | { key: string; type: "toggle"; toggle: ToggleFilter }
  | { key: string; type: "field"; index: number; name: string; value: string };

const TOGGLES: ToggleFilter[] = ["includeArchived", "onlyWithPhoto", "onlyWithoutPhoto", "negateTags", "matchAllTags"];

export function filterChips(state: SearchFilterState): FilterChip[] {
  const chips: FilterChip[] = [];

  if (state.image) {
    // An image search ignores the text query.
    chips.push({ key: "image", type: "image" });
  } else if (state.query) {
    chips.push({ key: "query", type: "query", text: state.query });
  }

  for (const [type, list] of [
    ["location", state.locations],
    ["tag", state.tags],
    ["entityType", state.entityTypes],
  ] as const) {
    for (const { id, name } of list) {
      chips.push({ key: `${type}:${id}`, type, id, text: name });
    }
  }

  if (state.insured === "yes" || state.insured === "no") {
    chips.push({ key: "insured", type: "insured", insured: state.insured });
  }

  for (const toggle of TOGGLES) {
    if (state[toggle]) {
      chips.push({ key: toggle, type: "toggle", toggle });
    }
  }

  state.fields.forEach(([name, value], index) => {
    if (name && value) {
      chips.push({ key: `field:${index}`, type: "field", index, name, value });
    }
  });

  return chips;
}

/** The `insured` API parameter; undefined leaves it unfiltered. */
export function insuredParam(filter: string): boolean | undefined {
  return filter === "yes" ? true : filter === "no" ? false : undefined;
}

/** Reads the `fields` URL parameter, which holds "name=value" once or many times. */
export function parseFieldParams(param: unknown): [string, string][] {
  const list = Array.isArray(param) ? param : typeof param === "string" ? [param] : [];
  return list.map(entry => {
    const text = String(entry);
    const split = text.indexOf("=");
    return split === -1 ? [text, ""] : [text.slice(0, split), text.slice(split + 1)];
  });
}
