import { afterEach, describe, expect, it, vi } from "vitest";
import { computed, effectScope, nextTick, reactive } from "vue";

import { emptySession, type SessionConfig } from "../lib/quick-add/session";
import type { EntityOut } from "../lib/api/types/data-contracts";
import { useQuickAddFields } from "./use-quick-add-fields";

const place = (id: string) => ({ id, name: `Shelf ${id}` }) as EntityOut;

function setup(patch: Partial<SessionConfig> = {}) {
  const session = reactive({ config: { ...emptySession().config, ...patch } });
  /** Lookups wait here until answered, each for the location configured when it began. */
  const lookups: { id: string; answer: (found?: EntityOut | null) => void }[] = [];
  const configure = vi.fn((change: Partial<SessionConfig>) => void Object.assign(session.config, change));
  const loadLocation = () =>
    new Promise<EntityOut | null>(resolve => {
      const id = session.config.locationId;
      lookups.push({ id, answer: (found = place(id)) => resolve(found) });
    });
  const scope = effectScope();
  const fields = scope.run(() =>
    useQuickAddFields({ config: computed(() => session.config), configure, loadLocation })
  )!;
  /** A change made by another tab, as the storage listener applies it. */
  const elsewhere = async (change: Partial<SessionConfig>) => {
    session.config = { ...session.config, ...change };
    await nextTick();
  };
  const answer = async (index: number, found?: EntityOut | null) => {
    lookups[index]!.answer(found);
    await nextTick();
  };
  return { fields, session, configure, lookups, elsewhere, answer, scope };
}

let scope: ReturnType<typeof effectScope> | undefined;
afterEach(() => scope?.stop());

function start(patch: Partial<SessionConfig> = {}) {
  const made = setup(patch);
  scope = made.scope;
  return made;
}

describe("the location field", () => {
  it("follows a location set elsewhere, without writing anything", async () => {
    const { fields, configure, elsewhere, answer } = start({ locationId: "a" });
    await answer(0);
    expect(fields.location.value?.id).toBe("a");

    await elsewhere({ locationId: "b" });
    // Never the old one, also while the new one is loading
    expect(fields.location.value).toBeNull();
    await answer(1);
    expect(fields.location.value?.name).toBe("Shelf b");

    await elsewhere({ locationId: "" });
    expect(fields.location.value).toBeNull();
    expect(configure).not.toHaveBeenCalled();
  });

  it("ignores a lookup that a later change overtook", async () => {
    const { fields, session, configure, elsewhere, answer } = start({ locationId: "a" });
    await elsewhere({ locationId: "b" });
    await answer(1);
    await answer(0);
    expect(fields.location.value?.id).toBe("b");
    expect(session.config.locationId).toBe("b");
    expect(configure).not.toHaveBeenCalled();
  });

  it("keeps the user's pick over a lookup still under way", async () => {
    const { fields, session, answer } = start({ locationId: "a" });
    fields.location.value = place("c");
    await answer(0);
    expect(session.config.locationId).toBe("c");
    expect(fields.location.value?.id).toBe("c");
  });

  it("writes the user clearing it", () => {
    const { fields, session } = start({ locationId: "a" });
    fields.location.value = null;
    expect(session.config.locationId).toBe("");
  });
});

describe("the number field", () => {
  it("follows the counter, and leaves equivalent typing alone", async () => {
    const { fields, elsewhere } = start({ nextNumber: 3 });
    await elsewhere({ nextNumber: 4 });
    expect(fields.number.value).toBe("4");

    fields.number.value = "05";
    fields.setNumber("05");
    await nextTick();
    expect(fields.number.value).toBe("05");

    fields.number.value = "";
    fields.setNumber("");
    await nextTick();
    expect(fields.number.value).toBe("");
  });
});
