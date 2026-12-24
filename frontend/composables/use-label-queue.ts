import { addEntries, consumeCopy, sanitize, setCopies, type NewEntry, type QueueEntry } from "~~/lib/label-queue";

// crypto.randomUUID needs a secure context, which a plain-HTTP server is not.
const newId = () => `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;

/** Bumped whenever a stored queue changes, here or in another tab. */
let revision: Ref<number> | undefined;

function changes() {
  if (!revision) {
    revision = ref(0);
    globalThis.addEventListener?.("storage", () => revision!.value++);
  }
  return revision;
}

function read(key: string): QueueEntry[] {
  try {
    return sanitize(JSON.parse(localStorage.getItem(key) ?? "[]"));
  } catch {
    return [];
  }
}

/**
 * The print queue of the signed-in user in the current collection, kept in this
 * browser. Storage is written directly, not through a watcher, so that a
 * confirmation still counts after the page that started the print is gone.
 *
 * `pinned` keeps to the collection that was current on creation. A page needs
 * that: its templates and API client stay on that collection, whichever one
 * another tab switches to.
 */
export function useLabelQueue({ pinned = false } = {}) {
  const auth = useAuthContext();
  const preferences = useViewPreferences();
  const changed = changes();

  const liveKey = () => {
    const user = auth.user;
    if (!user) return undefined;
    return `homebox/label-queue/v1/${user.id}/${preferences.value.collectionId || user.defaultGroupId}`;
  };

  const opened = pinned ? liveKey() : undefined;
  const currentKey = () => (pinned ? opened : liveKey());

  // Each change starts from what is stored now: another tab may have written since.
  function update(key: string | undefined, change: (queue: QueueEntry[]) => QueueEntry[]) {
    if (!key) return;
    localStorage.setItem(key, JSON.stringify(change(read(key))));
    changed.value++;
  }

  const key = computed(() => {
    void changed.value; // the user is not reactive, so look again after any change
    return currentKey();
  });
  const entries = computed(() => {
    void changed.value;
    const at = currentKey();
    return at ? read(at) : [];
  });
  /** Returns how many copies fitted; an entry holds only so many. */
  function addTo(key: string | undefined, added: NewEntry[]) {
    const total = (queue: QueueEntry[]) => queue.reduce((sum, e) => sum + e.copies, 0);
    let accepted = 0;
    update(key, queue => {
      const next = addEntries(queue, added, newId);
      accepted = total(next) - total(queue);
      return next;
    });
    return accepted;
  }

  const count = computed(() => entries.value.reduce((sum, e) => sum + e.copies, 0));

  return {
    key,
    entries,
    count,
    add: (added: NewEntry[]) => addTo(currentKey(), added),
    setCopies: (id: string, copies: number) => update(currentKey(), queue => setCopies(queue, id, copies)),
    remove: (id: string) => update(currentKey(), queue => queue.filter(e => e.id !== id)),
    clear: () => update(currentKey(), () => []),
    /** Keeps to the queue of this moment, for work that outlasts it. */
    bind() {
      const at = currentKey();
      return {
        /** Read afresh, so a change not yet announced to this tab counts. */
        read: () => (at ? read(at) : []),
        add: (added: NewEntry[]) => addTo(at, added),
        consume: (id: string) => update(at, queue => consumeCopy(queue, id)),
      };
    },
  };
}
