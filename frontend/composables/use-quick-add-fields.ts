import type { SessionConfig } from "../lib/quick-add/session";
import { computed, ref, shallowRef, watch } from "vue";
import type { EntitySummary } from "../lib/api/types/data-contracts";
import type { QuickAdd } from "./use-quick-add";

/**
 * The two settings fields that keep a value of their own. Another tab can change the
 * session under them, and a save uses the session, so they must follow it.
 */
export function useQuickAddFields(
  quickAdd: Pick<QuickAdd, "config" | "loadLocation"> & { configure: (patch: Partial<SessionConfig>) => unknown }
) {
  const { config } = quickAdd;

  const known = shallowRef<EntitySummary | null>(null);
  /** Shows a location only while it is the configured one; only a user's pick writes. */
  const location = computed({
    get: () => (known.value?.id === config.value.locationId ? known.value : null),
    set: (value: EntitySummary | null) => {
      const id = value?.id ?? "";
      quickAdd.configure({ locationId: id });
      if (config.value.locationId === id) known.value = value;
    },
  });
  watch(
    () => config.value.locationId,
    async id => {
      if (!id || known.value?.id === id) return;
      const found = await quickAdd.loadLocation();
      // A lookup that a later change overtook is not shown, and never written back.
      if (found && found.id === config.value.locationId) known.value = found;
    },
    { immediate: true }
  );

  // An empty field is not zero.
  const parse = (text: string | number) => (String(text).trim() === "" ? Number.NaN : Number(text));
  const format = (value: number) => (Number.isNaN(value) ? "" : String(value));
  const number = ref(format(config.value.nextNumber));
  watch(
    () => config.value.nextNumber,
    next => {
      // Leave what is being typed alone when it already means the same number.
      if (!Object.is(parse(number.value), next)) number.value = format(next);
    }
  );
  function setNumber(value: string | number) {
    quickAdd.configure({ nextNumber: parse(value) });
  }

  return { location, number, setNumber };
}
