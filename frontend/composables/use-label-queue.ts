import { useLocalStorage } from "@vueuse/core";

import { addEntries, consumeCopy, sanitize, setCopies, type NewEntry, type QueueEntry } from "~/lib/label-queue";

// crypto.randomUUID needs a secure context, which a plain-HTTP server is not.
const newId = () => `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;

/** The print queue of the signed-in user in the current collection, kept in this browser. */
export function useLabelQueue() {
  const auth = useAuthContext();
  const preferences = useViewPreferences();

  const key = computed(() => {
    const user = auth.user;
    const collection = preferences.value.collectionId || user?.defaultGroupId;
    return user ? `homebox/label-queue/v1/${user.id}/${collection}` : "homebox/label-queue/v1/signed-out";
  });
  const stored = useLocalStorage<unknown[]>(key, [], { writeDefaults: false });

  const entries = computed(() => (auth.user ? sanitize(stored.value) : []));
  const count = computed(() => entries.value.reduce((sum, e) => sum + e.copies, 0));

  function update(change: (queue: QueueEntry[]) => QueueEntry[]) {
    if (auth.user) stored.value = change(entries.value);
  }

  return {
    entries,
    count,
    add: (added: NewEntry[]) => update(queue => addEntries(queue, added, newId)),
    setCopies: (id: string, copies: number) => update(queue => setCopies(queue, id, copies)),
    consume: (id: string) => update(queue => consumeCopy(queue, id)),
    remove: (id: string) => update(queue => queue.filter(e => e.id !== id)),
    clear: () => update(() => []),
  };
}
