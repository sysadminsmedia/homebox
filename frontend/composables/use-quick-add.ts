import { computed, reactive } from "vue";
import { fileToPhotoPreview, deletePhoto, setPrimaryPhoto } from "../components/Form/photo-uploader";
import {
  FOLLOW_UP_TAG,
  LOOKUP_TIMEOUT_MS,
  MAX_PHOTOS,
  buildItemPayload,
  createItem,
  emptySession,
  itemName,
  parseSession,
  sessionProblem,
  uploadPhotos,
  within,
  type DraftPhoto,
  type Session,
  type SessionConfig,
  type SessionProblem,
  type UploadReport,
} from "../lib/quick-add/session";
import { exclusively, inTurn } from "../lib/quick-add/lock";
import { AttachmentTypes } from "../lib/api/types/non-generated";
import type { EntityCreate } from "../lib/api/types/data-contracts";

const DECODE_TIMEOUT_MS = 20_000;

// crypto.randomUUID needs a secure context, which a plain-HTTP server is not.
const newId = () => `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;

interface State {
  session: Session;
  /** Storage refused a write, so what is in memory is the newer of the two. */
  unstored: boolean;
  photos: DraftPhoto[];
  /** Photo sources still being captured or decoded. */
  pendingSources: number;
  /** The id of the save under way in this page. */
  running: string | null;
  lastSaved: { itemId: string; name: string } | null;
  /** The photos of failed uploads, which may be the only copies of a camera shot. */
  failedPhotos: Record<string, DraftPhoto[]>;
  /**
   * The reports of the photos above. Another tab can dismiss the stored report without
   * having the photos, so this tab shows its own until they are dismissed here.
   */
  heldReports: Record<string, UploadReport>;
  /** The draft photos each unconfirmed create was made with. */
  attempted: Record<string, { name: string; photos: DraftPhoto[] }>;
}

// Kept outside the page, so that drafts and a running save survive navigating away and back.
const states = new Map<string, State>();
let listening = false;

function read(key: string): Session {
  try {
    return parseSession(localStorage.getItem(key));
  } catch {
    return emptySession();
  }
}

/** Each change starts from what is stored now: another tab may have written since. */
function write(key: string, state: State, change: (session: Session) => void) {
  const session = state.unstored ? (JSON.parse(JSON.stringify(state.session)) as Session) : read(key);
  change(session);
  state.session = session;
  try {
    localStorage.setItem(key, JSON.stringify(session));
    state.unstored = false;
  } catch (error) {
    console.warn("failed to store the Quick Add session", error);
    state.unstored = true;
  }
}

/** Keeps photos that did not upload, with a report of them both here and in storage. */
function hold(state: State, session: Session, report: Omit<UploadReport, "failedNames">, photos: DraftPhoto[]) {
  const held = { ...report, failedNames: photos.map(p => p.photoName) };
  session.reports.push(held);
  state.failedPhotos[report.saveId] = photos;
  state.heldReports[report.saveId] = held;
}

/**
 * Applies the answer about an unconfirmed item to the photos it was saved with, whichever
 * tab gave it. If the item exists, they leave the draft, so that they cannot end up on
 * the next one, and are kept for download: they were never uploaded.
 */
function reconcile(key: string, state: State) {
  for (const [saveId, { name, photos }] of Object.entries(state.attempted)) {
    const created = state.session.settled[saveId];
    if (created === undefined || saveId === state.running) continue;
    // eslint-disable-next-line @typescript-eslint/no-dynamic-delete
    delete state.attempted[saveId];
    if (!created) continue;

    state.photos = state.photos.filter(p => !photos.some(kept => kept.id === p.id));
    write(key, state, session => hold(state, session, { saveId, itemId: "", name }, photos));
  }
}

function listen() {
  if (listening) return;
  listening = true;
  globalThis.addEventListener?.("storage", event => {
    const key = (event as StorageEvent).key;
    const state = key ? states.get(key) : undefined;
    if (!state || state.unstored) return;
    state.session = read(key!);
    reconcile(key!, state);
  });
  globalThis.addEventListener?.("beforeunload", event => {
    const unsaved = [...states.values()].some(
      s => s.photos.length > 0 || s.running || Object.keys(s.failedPhotos).length > 0
    );
    if (unsaved) event.preventDefault();
  });
}

export type SaveOutcome =
  | { kind: "saved"; name: string; itemId: string; failed: number }
  | { kind: "uncertain" }
  | { kind: "rejected" }
  | { kind: "unavailable" }
  /** Another tab is in the middle of creating an item, or left one unconfirmed. */
  | { kind: "busy" }
  | { kind: "invalid"; problem: SessionProblem }
  | { kind: "ignored" };

type CreateResult =
  | { kind: "saved"; itemId: string; name: string }
  | Extract<SaveOutcome, { kind: "uncertain" | "rejected" | "busy" | "invalid" }>;

export interface AddResult {
  /** Why nothing was taken at all. */
  refused?: "saving" | "unresolved";
  /** How many were left out because an item takes no more. */
  dropped: number;
  unreadable: number;
}

/**
 * The Quick Add session of the signed-in user in the collection that is current now. The
 * collection, the stored session and the API client are all fixed here: another tab can
 * switch collections at any time, and a save must not follow it half way.
 */
export function useQuickAdd() {
  const user = useAuthContext().user!;
  const collection = useViewPreferences().value.collectionId || user.defaultGroupId;
  const key = `homebox/quick-add/v1/${user.id}/${collection}`;
  const api = useUserApi();

  listen();
  let state = states.get(key);
  if (!state) {
    state = reactive<State>({
      session: read(key),
      unstored: false,
      photos: [],
      pendingSources: 0,
      running: null,
      lastSaved: null,
      failedPhotos: {},
      heldReports: {},
      attempted: {},
    }) as State;
    states.set(key, state);
  } else if (!state.unstored) {
    state.session = read(key);
  }
  const s = state;

  const update = (change: (session: Session) => void) => write(key, s, change);
  reconcile(key, s);

  const pendingSaves = computed(() =>
    Object.entries(s.session.pending)
      .filter(([saveId]) => saveId !== s.running)
      .map(([saveId, pending]) => ({ saveId, ...pending }))
  );
  /** Creates whose outcome is unknown. Saving waits until the user has checked them. */
  const unresolved = computed(() => pendingSaves.value.filter(p => p.stage === "creating"));
  /** Items that exist, whose uploads were cut off by a reload. */
  const interrupted = computed(() => pendingSaves.value.flatMap(p => (p.stage === "uploading" ? [p] : [])));

  const saving = computed(() => s.running !== null);
  const locked = computed(() => saving.value || s.pendingSources > 0 || unresolved.value.length > 0);
  const refusal = (): AddResult["refused"] =>
    saving.value ? "saving" : unresolved.value.length > 0 ? "unresolved" : undefined;

  function configure(patch: Partial<SessionConfig>) {
    if (locked.value) return;
    update(session => Object.assign(session.config, patch));
  }

  function setActive(active: boolean) {
    update(session => (session.active = active));
  }

  /**
   * Takes photos from the camera, the picker or the clipboard. The source counts as
   * pending from the moment of the call, so that no save can start underneath it.
   */
  async function addFiles(source: File[] | Promise<File[]>): Promise<AddResult> {
    const result: AddResult = { dropped: 0, unreadable: 0 };
    const refused = refusal();
    if (refused) {
      if (source instanceof Promise) source.catch(() => {});
      return { ...result, refused };
    }

    s.pendingSources++;
    try {
      const files = await within(DECODE_TIMEOUT_MS, Promise.resolve(source));
      const decoded: DraftPhoto[] = [];
      for (const file of files) {
        // Do not decode what there is no room for.
        if (s.photos.length + decoded.length >= MAX_PHOTOS) {
          result.dropped++;
          continue;
        }
        try {
          decoded.push({ ...(await within(DECODE_TIMEOUT_MS, fileToPhotoPreview(file))), id: newId() });
        } catch (error) {
          console.error(error);
          result.unreadable++;
        }
      }
      // Another source may have filled up the strip in the meantime.
      for (const photo of decoded) {
        if (s.photos.length >= MAX_PHOTOS) result.dropped++;
        else s.photos.push({ ...photo, primary: !s.photos.some(p => p.primary) });
      }
    } catch (error) {
      console.error(error);
      result.unreadable++;
    } finally {
      s.pendingSources--;
    }
    return result;
  }

  function removePhoto(id: string) {
    if (refusal()) return;
    s.photos = deletePhoto(
      s.photos,
      s.photos.findIndex(p => p.id === id)
    ) as DraftPhoto[];
  }

  function makePrimary(id: string) {
    if (refusal()) return;
    s.photos = setPrimaryPhoto(
      s.photos,
      s.photos.findIndex(p => p.id === id)
    ) as DraftPhoto[];
  }

  /**
   * The tags to create the item with, adding the follow-up tag if the session wants it.
   * The server allows two tags of one name, so tabs take turns at looking for it and
   * creating it.
   */
  function tagsFor(config: SessionConfig) {
    if (!config.followUpTag) return lookUpTags(config);
    // The tab ahead looks up and creates, each within its own time limit.
    return inTurn(`${key}/follow-up-tag`, () => lookUpTags(config), 2 * LOOKUP_TIMEOUT_MS);
  }

  async function lookUpTags(config: SessionConfig): Promise<string[] | null> {
    if (config.tagIds.length === 0 && !config.followUpTag) return [];

    const tags = await within(LOOKUP_TIMEOUT_MS, api.tags.getAll());
    if (tags.error || !Array.isArray(tags.data)) return null;

    const ids = config.tagIds.filter(id => tags.data.some(tag => tag.id === id));
    if (!config.followUpTag) return ids;

    const existing = tags.data.find(tag => tag.name.toLowerCase() === FOLLOW_UP_TAG.toLowerCase());
    if (existing) return [...ids, existing.id];

    const created = await within(
      LOOKUP_TIMEOUT_MS,
      api.tags.create({ name: FOLLOW_UP_TAG, color: "", description: "", icon: "" })
    );
    return created.error || !created.data?.id ? null : [...ids, created.data.id];
  }

  async function prepare(config: SessionConfig) {
    try {
      const types = await within(LOOKUP_TIMEOUT_MS, api.entityTypes.getAll());
      // The same default as the create dialog
      const type = types.error || !Array.isArray(types.data) ? undefined : types.data.find(t => !t.isLocation);
      if (!type) return null;

      const tagIds = await tagsFor(config);
      return tagIds && buildItemPayload(config, type.id, tagIds);
    } catch (error) {
      console.error(error);
      return null;
    }
  }

  async function save(): Promise<SaveOutcome> {
    if (locked.value || s.photos.length === 0) return { kind: "ignored" };

    const config: SessionConfig = { ...s.session.config, tagIds: [...s.session.config.tagIds] };
    const problem = sessionProblem(config);
    if (problem) return { kind: "invalid", problem };

    const photos = [...s.photos];
    const saveId = newId();
    s.running = saveId;

    try {
      const payload = await prepare(config);
      if (!payload) return { kind: "unavailable" };

      const created = await create(saveId, config, payload, photos);
      if (created.kind !== "saved") return created;
      const { itemId, name } = created;

      const failed = await uploadPhotos(
        (photo, primary, signal) =>
          api.items.attachments.add(itemId, photo.file, photo.photoName, AttachmentTypes.Photo, primary, signal),
        photos
      );

      update(session => {
        // eslint-disable-next-line @typescript-eslint/no-dynamic-delete
        delete session.pending[saveId];
        if (failed.length > 0) hold(s, session, { saveId, itemId, name }, failed);
      });
      s.photos = s.photos.filter(p => !photos.some(sent => sent.id === p.id));
      s.lastSaved = { itemId, name };

      return { kind: "saved", name, itemId, failed: failed.length };
    } finally {
      s.running = null;
      // Another tab may have answered while this save was still winding down.
      reconcile(key, s);
    }
  }

  /**
   * Claims a number and creates the item. One tab at a time, taking the number as it is
   * stored by then: another tab may have used the one this save started with.
   */
  function create(saveId: string, config: SessionConfig, payload: EntityCreate, photos: DraftPhoto[]) {
    return exclusively(key, async (granted): Promise<CreateResult> => {
      if (!granted) return { kind: "busy" };

      let number: number | undefined;
      let problem: SessionProblem | null = null;
      let name = "";
      // Written before the request, so that a reload in the middle of it asks the user to check.
      update(session => {
        if (Object.values(session.pending).some(p => p.stage === "creating")) return;
        const claimed = { ...config, nextNumber: session.config.nextNumber };
        problem = sessionProblem(claimed);
        if (problem) return;
        number = claimed.nextNumber;
        name = itemName(claimed.baseName, number);
        session.pending[saveId] = { stage: "creating", name, number };
      });
      if (problem) return { kind: "invalid", problem };
      if (number === undefined) return { kind: "busy" };

      s.attempted[saveId] = { name, photos };
      const outcome = await createItem(signal => api.items.create({ ...payload, name }, signal));
      if (outcome.kind === "uncertain") return outcome;
      // eslint-disable-next-line @typescript-eslint/no-dynamic-delete
      delete s.attempted[saveId];
      if (outcome.kind === "rejected") {
        // eslint-disable-next-line @typescript-eslint/no-dynamic-delete
        update(session => delete session.pending[saveId]);
        return outcome;
      }

      const itemId = outcome.id;
      const claimed = number;
      update(session => {
        session.pending[saveId] = { stage: "uploading", name, number: claimed, itemId };
        advance(session, claimed);
      });
      return { kind: "saved", itemId, name };
    });
  }

  /** Never moves backwards, so the same number cannot be counted twice. */
  function advance(session: Session, saved: number) {
    session.config.nextNumber = Math.max(session.config.nextNumber, saved + 1);
  }

  /**
   * The user's answer after checking whether an unconfirmed item exists. Refused, with
   * false, while a create is running in another tab: the item in question may be it.
   */
  function resolve(saveId: string, created: boolean) {
    return exclusively(key, async granted => {
      if (granted) settle(saveId, created);
      return granted;
    });
  }

  function settle(saveId: string, created: boolean) {
    update(session => {
      const pending = session.pending[saveId];
      if (!pending) return;
      // eslint-disable-next-line @typescript-eslint/no-dynamic-delete
      delete session.pending[saveId];
      if (created) advance(session, pending.number);
      session.settled = Object.fromEntries([...Object.entries(session.settled), [saveId, created]].slice(-20));
    });
    reconcile(key, s);
  }

  function dismiss(saveId: string) {
    update(session => {
      // eslint-disable-next-line @typescript-eslint/no-dynamic-delete
      delete session.pending[saveId];
      session.reports = session.reports.filter(r => r.saveId !== saveId);
    });
    // eslint-disable-next-line @typescript-eslint/no-dynamic-delete
    delete s.failedPhotos[saveId];
    // eslint-disable-next-line @typescript-eslint/no-dynamic-delete
    delete s.heldReports[saveId];
  }

  /**
   * Looks up the stored location, forgetting it only when the server says it is gone.
   * Any other failure leaves it, and the server checks it again on save.
   */
  async function loadLocation() {
    const id = s.session.config.locationId;
    if (!id) return null;
    try {
      const reply = await within(LOOKUP_TIMEOUT_MS, api.items.getLocation(id));
      // Another location may have been picked while this one was looked up.
      if (reply.status === 404 && s.session.config.locationId === id) configure({ locationId: "" });
      return reply.error ? null : reply.data;
    } catch (error) {
      console.error(error);
      return null;
    }
  }

  return {
    state: s,
    config: computed(() => s.session.config),
    active: computed(() => s.session.active),
    nextName: computed(() => itemName(s.session.config.baseName, s.session.config.nextNumber)),
    problem: computed(() => sessionProblem(s.session.config)),
    reports: computed(() => {
      const stored = s.session.reports;
      const dropped = Object.values(s.heldReports).filter(held => !stored.some(r => r.saveId === held.saveId));
      return [...stored, ...dropped];
    }),
    unresolved,
    interrupted,
    saving,
    locked,
    configure,
    setActive,
    addFiles,
    removePhoto,
    makePrimary,
    save,
    resolve,
    dismiss,
    loadLocation,
  };
}

export type QuickAdd = ReturnType<typeof useQuickAdd>;
