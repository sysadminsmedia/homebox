import { MATCHING_MODES, type MatchingMode } from "~~/lib/box-code/match";
import { sanitizeRules, type LabelRule } from "~~/lib/box-code/rules";

const RULES_KEY = "homebox/box-code/rules/v1";
const MODE_KEY = "homebox/box-code/matching-mode";

/** Label rules and the matching mode, kept in this browser. */
export function useBoxSettings() {
  const rules = useLocalStorage<LabelRule[]>(RULES_KEY, [], {
    serializer: {
      read: stored => {
        try {
          return sanitizeRules(JSON.parse(stored));
        } catch {
          return [];
        }
      },
      write: value => JSON.stringify(value),
    },
  });
  const mode = useLocalStorage<MatchingMode>(MODE_KEY, "compatible", {
    serializer: {
      read: stored => MATCHING_MODES.find(m => m === stored) ?? "compatible",
      write: value => value,
    },
  });
  return { rules, mode };
}
