import { describe, expect, it } from "vitest";
import {
  areAllScopesGranted,
  highestScopesPerDomain,
  isScopeChecked,
  isScopeImplied,
  parseScope,
  toggleScopeSelection,
} from "./oauth-scopes";

const ALL_SCOPES = [
  "inventory:read",
  "inventory:write",
  "inventory:delete",
  "account:read",
  "account:write",
  "groups:read",
  "groups:write",
  "groups:delete",
  "notifiers:read",
  "notifiers:write",
  "notifiers:delete",
];

describe("oauth-scopes", () => {
  it("parses valid domain:action scopes and rejects invalid values", () => {
    expect(parseScope("inventory:read")).toEqual({ domain: "inventory", level: 1 });
    expect(parseScope("inventory:write")).toEqual({ domain: "inventory", level: 2 });
    expect(parseScope("inventory:delete")).toEqual({ domain: "inventory", level: 3 });
    expect(parseScope("account:admin")).toBeNull();
    expect(parseScope(":read")).toBeNull();
    expect(parseScope("inventory:")).toBeNull();
    expect(parseScope("invalid")).toBeNull();
  });

  it("reports implied scopes within the same domain", () => {
    expect(isScopeImplied(["inventory:delete"], "inventory:read")).toBe(true);
    expect(isScopeImplied(["inventory:delete"], "inventory:write")).toBe(true);
    expect(isScopeImplied(["inventory:delete"], "inventory:delete")).toBe(false);
    expect(isScopeImplied(["inventory:delete"], "groups:read")).toBe(false);
    expect(isScopeImplied(["account:write"], "account:read")).toBe(true);
    expect(isScopeImplied(["inventory:read"], "inventory:write")).toBe(false);
  });

  it("checks both explicitly selected and implied scopes", () => {
    expect(isScopeChecked(["inventory:write"], "inventory:read")).toBe(true);
    expect(isScopeChecked(["inventory:write"], "inventory:write")).toBe(true);
    expect(isScopeChecked(["inventory:write"], "inventory:delete")).toBe(false);
    expect(isScopeChecked(["custom:scope"], "custom:scope")).toBe(true);
  });

  it("selects the highest scope per domain for Select all", () => {
    expect(highestScopesPerDomain(ALL_SCOPES)).toEqual([
      "inventory:delete",
      "account:write",
      "groups:delete",
      "notifiers:delete",
    ]);
    expect(highestScopesPerDomain([...ALL_SCOPES, "custom:special"])).toEqual([
      "inventory:delete",
      "account:write",
      "groups:delete",
      "notifiers:delete",
      "custom:special",
    ]);
  });

  it("toggles scopes without leaving unintended intermediate scopes behind", () => {
    const start = ["inventory:read"];
    const expanded = toggleScopeSelection(start, "inventory:delete", true);
    expect(expanded).toEqual(["inventory:read", "inventory:delete"]);
    expect(isScopeChecked(expanded, "inventory:write")).toBe(true);
    expect(toggleScopeSelection(expanded, "inventory:delete", true)).toEqual(expanded);

    const reverted = toggleScopeSelection(expanded, "inventory:delete", false);
    expect(reverted).toEqual(["inventory:read"]);
    expect(isScopeChecked(reverted, "inventory:write")).toBe(false);
  });

  it("detects when all available scopes are granted", () => {
    expect(areAllScopesGranted([], ALL_SCOPES)).toBe(false);
    expect(areAllScopesGranted(["inventory:delete"], ALL_SCOPES)).toBe(false);
    expect(areAllScopesGranted(highestScopesPerDomain(ALL_SCOPES), ALL_SCOPES)).toBe(true);
    expect(areAllScopesGranted([], [])).toBe(false);
  });
});
