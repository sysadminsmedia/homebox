const SCOPE_LEVELS: Record<string, number> = {
  read: 1,
  write: 2,
  delete: 3,
};

export interface ParsedScope {
  domain: string;
  level: number;
}

export function parseScope(scope: string): ParsedScope | null {
  const idx = scope.indexOf(":");
  if (idx <= 0 || idx === scope.length - 1) return null;
  const domain = scope.slice(0, idx);
  const action = scope.slice(idx + 1);
  const level = SCOPE_LEVELS[action];
  if (!level) return null;
  return { domain, level };
}

/**
 * Reports whether `scope` is already granted by a higher-level scope in the
 * same domain inside `selected` (matching backend ScopeAllows semantics).
 */
export function isScopeImplied(selected: string[], scope: string): boolean {
  const target = parseScope(scope);
  if (!target) return false;
  return selected.some(candidate => {
    if (candidate === scope) return false;
    const parsed = parseScope(candidate);
    return parsed !== null && parsed.domain === target.domain && parsed.level > target.level;
  });
}

export function isScopeChecked(selected: string[], scope: string): boolean {
  return selected.includes(scope) || isScopeImplied(selected, scope);
}

/**
 * Returns the highest-level scope per domain from `available`, ordered by
 * first appearance in `available`. Used by "Select all" so unchecking any
 * domain's top checkbox removes access to that entire domain cleanly.
 */
export function highestScopesPerDomain(available: string[]): string[] {
  const highest = new Map<string, { scope: string; level: number }>();
  const unparsed: string[] = [];

  for (const scope of available) {
    const parsed = parseScope(scope);
    if (!parsed) {
      unparsed.push(scope);
      continue;
    }
    const existing = highest.get(parsed.domain);
    if (!existing || parsed.level > existing.level) {
      highest.set(parsed.domain, { scope, level: parsed.level });
    }
  }

  return [...Array.from(highest.values(), entry => entry.scope), ...unparsed];
}

export function toggleScopeSelection(selected: string[], scope: string, checked: boolean): string[] {
  if (checked) {
    if (selected.includes(scope)) return selected;
    return [...selected, scope];
  }
  return selected.filter(item => item !== scope);
}

export function areAllScopesGranted(selected: string[], available: string[]): boolean {
  return available.length > 0 && available.every(scope => isScopeChecked(selected, scope));
}
