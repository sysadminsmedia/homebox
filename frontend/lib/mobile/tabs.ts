/** The configurable slots of the phone's bottom tab bar. */
export const CENTER_ACTIONS = ["add", "scan"] as const;
export const PRIMARY_TABS = ["locations", "tags"] as const;

export type CenterAction = (typeof CENTER_ACTIONS)[number];
export type PrimaryTab = (typeof PRIMARY_TABS)[number];

export const DEFAULT_CENTER_ACTION: CenterAction = "add";
export const DEFAULT_PRIMARY_TAB: PrimaryTab = "locations";

export function resolveCenterAction(value: unknown): CenterAction {
  return CENTER_ACTIONS.includes(value as CenterAction) ? (value as CenterAction) : DEFAULT_CENTER_ACTION;
}

export function resolvePrimaryTab(value: unknown): PrimaryTab {
  return PRIMARY_TABS.includes(value as PrimaryTab) ? (value as PrimaryTab) : DEFAULT_PRIMARY_TAB;
}
