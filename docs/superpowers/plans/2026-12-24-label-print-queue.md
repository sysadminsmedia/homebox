# Label Print Queue Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Queue P-touch labels in the browser, then print them as one chain per tape width, asking for a cassette change between widths.

**Architecture:** The queue lives in `localStorage`, and all logic over it is pure TypeScript. Each width group is one call to the existing `printLabels`, which is already one printer job. A new queue page drives the groups. No backend or WASM change.

**Tech Stack:** Nuxt 4 / Vue 3, `localStorage` (written directly: a `useLocalStorage` watcher stops with its page and lost confirmations, found in review), vitest, Playwright.

**Spec:** the Design section below (extends `docs/superpowers/specs/2026-12-23-ptouch-web-printing-design.md`).

## Design

### What you asked for

Queue label prints, stored in `localStorage`. When printing, group by label width, print each group, and prompt when the cassette must change. Queued labels print as a chain to minimise waste.

### What "chain" means here

The printer leaves about 23 mm of blank tape in front of the first label of every job. A batch is already one job: one blank run, then each label with 2 mm margins, cut apart. So the queue sends **everything of one width as a single job**, whatever items, templates or times it was queued from. You pay the 23 mm once per cassette instead of once per print.

- The last label of a group is fed out and cut before you are asked to swap. Otherwise it would still be inside the printer when you pull the cassette.
- Labels are still cut apart. Leaving them joined as one strip would not shorten the margins, and it would need a new job format tested on the printer. If by "chain" you meant an uncut strip, say so.

### Approaches

| Approach | Trade-off |
| --- | --- |
| **A. P-touch only, one job per width (chosen)** | Reuses the print driver unchanged. Only 12 mm and 24 mm tape templates can be queued. |
| B. Queue any template, send each group to the server printer or browser print | Covers DK and sheet labels, but there are no cassette prompts to drive and no control over chaining. |
| C. Render one long image per width in the browser | Could drop the gaps between labels, but moves layout out of the renderer and risks unscannable codes. |

### Behaviour

- **Adding:** "Add to queue" in the print dialog, the batch page and the print button's menu (the menu entry only when your default template is a tape template). Offered only for tape templates, in browsers with WebUSB.
- **Entries:** template, item or location, name and copies. Adding the same template and entity again adds the copies (at most 100).
- **Scope:** one queue per signed-in user and collection, in this browser only. It is not synced.
- **Width:** read from the template when you print, not when you queue. Labels also render then, so they show current data.
- **Queue page** (`/label-templates/queue`): entries grouped by width; change copies, remove, clear, print all.
- **Order:** narrowest first. If the printer already holds another queued width, that group goes first.
- **Prompt:** "Load the 24 mm cassette, then continue", with Continue and Stop. Shown before each later group, and before the first if the loaded tape matches none.
- **Removal:** one copy leaves the queue each time the printer confirms a label. After any failure, what did not print is still queued.

## Global Constraints

- Entries are removed only on a confirmed print. Nothing is retried automatically.
- Tape widths come from the preset's `tapeMm`; do not hard-code 12 or 24.
- Do not change `ptouch-wasm/` or `frontend/lib/ptouch/driver.ts`.
- New text goes only in `frontend/locales/en.json`.
- Storage key: `homebox/label-queue/v1/<userId>/<collectionId || defaultGroupId>`.
- Do not run `task test:ci` or `task test:e2e` on macOS; their teardown runs `pkill api`. Start the server yourself and kill it by PID.

## Review Focus

- **A queued item or template was deleted:** nothing else is lost; the entry is marked so you can remove it, and a missing template is excluded from printing (tests in Tasks 1 and 2).
- **A printer error mid-chain:** the last confirmed label may still be inside the printer. The error message says to check for it and feed it out (copy in Task 3).
- **The queue changes while printing** (another tab, or "Add to queue"): the run prints what it started with and removes only those copies (Task 2).
- **The page is left or reloaded mid-print:** leaving in the app stops before the next label; reload asks for confirmation (Task 3).
- **Corrupt or hand-edited `localStorage`:** bad entries are dropped and the page still loads (Task 1).

---

## File Structure

| File | Holds |
| --- | --- |
| `frontend/lib/label-queue.ts` (new) | Entry type and pure operations: add, consume, group, expand |
| `frontend/lib/ptouch/queue.ts` (new) | Order of groups, prompting, what was confirmed; no Vue, no USB |
| `frontend/composables/use-label-queue.ts` (new) | The stored queue for this user and collection |
| `frontend/pages/label-templates/queue.vue` (new) | List, edit, print, prompt |
| `PrintDialog.vue`, `PrintButton.vue`, `batch.vue`, `label-templates/index.vue` | Entry points |

### Task 1: Queue model and storage

**Files:**
- Create: `frontend/lib/label-queue.ts`, `frontend/lib/label-queue.test.ts`, `frontend/composables/use-label-queue.ts`

**Interfaces — Produces:**

```ts
export interface QueueEntry {
  id: string; templateId: string; kind: "item" | "location";
  entityId: string; name: string; copies: number;
}
export type NewEntry = Omit<QueueEntry, "id">;
export interface WidthGroup { tapeMm: number; entries: QueueEntry[]; labels: number }

export function sanitize(raw: unknown): QueueEntry[];
export function addEntries(queue: QueueEntry[], added: NewEntry[], newId: () => string): QueueEntry[];
export function setCopies(queue: QueueEntry[], id: string, copies: number): QueueEntry[]; // clamps 1..100
export function consumeCopy(queue: QueueEntry[], id: string): QueueEntry[]; // drops at 0; unknown id is a no-op
export function groupByWidth(queue: QueueEntry[], tapeMmOf: (templateId: string) => number | undefined):
  { groups: WidthGroup[]; unprintable: QueueEntry[] };

// composable
export function useLabelQueue(): {
  entries: ComputedRef<QueueEntry[]>; count: ComputedRef<number>; // count = total copies
  add(added: NewEntry[]): void; setCopies(id: string, copies: number): void;
  consume(id: string): void; remove(id: string): void; clear(): void;
};
```

- [ ] **Step 1: Write failing tests** (`newId` returns "1", "2", …)

```ts
it("merges the same template and entity, capped at 100", () => {
  const q = addEntries(addEntries([], [a(60)], newId), [a(60)], newId);
  expect(q).toHaveLength(1);
  expect(q[0].copies).toBe(100);
});
it("keeps the same entity on another template apart", () => {
  expect(addEntries([], [a(1), { ...a(1), templateId: "t2" }], newId)).toHaveLength(2);
});
it("consumes one copy at a time and ignores unknown ids", () => {
  const q = addEntries([], [a(2)], newId);
  expect(consumeCopy(q, q[0].id)[0].copies).toBe(1);
  expect(consumeCopy(consumeCopy(q, q[0].id), q[0].id)).toEqual([]);
  expect(consumeCopy(q, "gone")).toEqual(q);
});
it("groups by width, narrowest first, keeping queue order", () => {
  // t24, t12, t12b, gone -> groups [12: [t12, t12b], 24: [t24]], unprintable [gone]
});
it("drops anything that is not an entry", () => {
  expect(sanitize("nonsense")).toEqual([]);
  expect(sanitize([null, { id: "1" }, { ...valid, copies: -3 }, valid])).toEqual([valid]);
});
```

- [ ] **Step 2:** `cd frontend && pnpm install && pnpm exec vitest --run --config ./test/vitest.config.ts lib/label-queue.test.ts` — expect FAIL (module missing).
- [ ] **Step 3: Implement** the model, then the composable: `useLocalStorage<unknown>(key, [])` with a reactive key from `useAuthContext().user` and `useViewPreferences().value.collectionId`, every read through `sanitize`. With no user yet, `entries` is empty and writes do nothing.
- [ ] **Step 4:** Rerun; expect PASS.
- [ ] **Step 5:** `git commit -m "feat(labels): store a print queue in the browser"`

### Task 2: Running the queue

**Files:**
- Create: `frontend/lib/ptouch/queue.ts`, `frontend/lib/ptouch/queue.test.ts`

**Interfaces — Consumes:** `WidthGroup`, `PtouchError` (`kind`, `loadedMm`, `printed`).

**Produces:**

```ts
export interface QueueRun {
  groups: WidthGroup[]; // a snapshot; later queue edits do not affect the run
  print(tapeMm: number, labels: QueueEntry[], onProgress: (printed: number) => void):
    Promise<{ printed: number; cancelled: boolean }>; // labels holds one element per copy
  /** Resolves false to stop. `loadedMm` is set when the printer reported another tape. */
  confirmSwap(tapeMm: number, loadedMm?: number): Promise<boolean>;
  confirmed(entryId: string): void; // once per printed label
}
export function runQueue(run: QueueRun): Promise<"done" | "stopped">;
```

Rules `runQueue` follows:
- The first group is tried without asking; each later group calls `confirmSwap(tapeMm)` first.
- `wrong_tape` with `printed === 0` and `loadedMm` set (nothing was sent): if the group in hand is the first and `loadedMm` is another pending width, print that group first. Otherwise call `confirmSwap(tapeMm, loadedMm)` and retry the same group.
- `cancelled` returns `"stopped"`. Any other error propagates.
- `confirmed` is driven by `onProgress`, so labels printed before a failure are still reported.

- [ ] **Step 1: Write failing tests** with a fake `print` that takes a "loaded width" variable:

| Test | Asserts |
| --- | --- |
| `prints each width as one batch` | 12 mm entries of two templates, copies 2 and 1, arrive in one `print` call of 3 labels |
| `asks before each later width` | calls are print 12, confirm 24, print 24 |
| `starts with the loaded width` | loaded 24: print 24 comes first, then confirm 12; no prompt before 24 |
| `asks again while the wrong tape is loaded` | `confirmSwap(12, 0)` repeats until the fake is loaded with 12 |
| `stops when the user declines` | returns `"stopped"`, later groups never printed |
| `reports labels confirmed before a failure` | error after 2 of 3: `confirmed` called twice, `runQueue` rejects with that error |
| `stops on cancel` | cancelled result: no further `confirmSwap` |

- [ ] **Step 2:** Run `pnpm exec vitest --run --config ./test/vitest.config.ts lib/ptouch/queue.test.ts` — expect FAIL.
- [ ] **Step 3: Implement `runQueue`.**
- [ ] **Step 4:** Rerun; expect PASS.
- [ ] **Step 5:** `git commit -m "feat(labels): print a queue one tape width at a time"`

### Task 3: Queue page

**Files:**
- Create: `frontend/pages/label-templates/queue.vue`
- Modify: `frontend/pages/label-templates/index.vue` (header button "Print queue (n)"), `frontend/components/LabelTemplate/PrintDialog.vue` (move `ptouchMessage` out), `frontend/locales/en.json`
- Create: `frontend/composables/use-ptouch-message.ts` — `usePtouchMessage(): (error: unknown, neededMm: number) => string`, the body now in `PrintDialog.vue`

**Interfaces — Consumes:** `useLabelQueue`, `runQueue`, `usePtouch`, `useLabelTemplates`, `useLabelPresetLookup`, `batchLabels`.

- [ ] **Step 1: Build the page.** `auth` middleware. One section per width with name, template, copies input and remove button per entry, and label totals. Unprintable entries are listed separately ("template was deleted or is no longer tape"). "Print queue" and "Clear" (with `useConfirm`).
  - Click: `chooseDevice()` first, while the user gesture counts, then `runQueue`. `print` maps to `printLabels({ device, tapeMm, labels, signal, onProgress })`, building `labels` with `batchLabels` keyed on entry id and `render` calling `render`/`renderLocations` with PNG.
  - `confirmSwap` shows an inline panel (`role="alertdialog"`) with Continue and Stop.
  - While running: progress "label n of m (24 mm)", Cancel, edits disabled, `beforeunload` guard. Unmount aborts and declines any pending prompt.
  - Render failure: mark the entry that failed "Couldn't render this label. Remove it and print again."
  - `PtouchError`: show the shared message plus, when `printed > 0`: "Check that the last label came out; if not, feed and cut it on the printer."
  - Without WebUSB, Print is disabled with the existing `ptouch_unsupported` text.
- [ ] **Step 2: Verify.** `cd ptouch-wasm && ./build.sh`, then `cd ../frontend && pnpm typecheck && pnpm lint:ci` — expect no errors.
- [ ] **Step 3:** `git commit -m "feat(labels): add the print queue page"`

### Task 4: Adding to the queue

**Files:**
- Modify: `PrintDialog.vue`, `PrintButton.vue`, `frontend/pages/label-templates/batch.vue`, `frontend/locales/en.json`

**Interfaces — Consumes:** `useLabelQueue().add(NewEntry[])`.

- [ ] **Step 1: Add the three entry points** as described under Behaviour. Each adds one entry per selected entity with its copy count, keeps selection order, and toasts "Added n labels to the queue" with a "View queue" action. The dialog closes; the batch page keeps its selection. The dialog resolves names before adding (`loadNames`, extended to locations, which it does not handle today).
- [ ] **Step 2: Verify** with `pnpm typecheck && pnpm lint:ci`.
- [ ] **Step 3:** `git commit -m "feat(labels): queue labels from the print dialog, button and batch page"`

### Task 5: End-to-end test and docs

**Files:**
- Create: `frontend/test/e2e/label-queue.browser.spec.ts`
- Modify: `docs/src/content/docs/en/user-guide/label-templates.mdx` (new "Print queue" subsection under Printing)

- [ ] **Step 1: Write the spec** (Chromium only, demo account as in `label-editor.browser.spec.ts`). `addInitScript` installs a fake `navigator.usb` PT-D610BT whose loaded width the test sets; its status packets have the layout of `packet()` in `ptouch-wasm/tests/session.rs`. It answers the status request, and after each page sends "completed" then "waiting". Create a 12 mm and a 24 mm template and queue one label of each.
  - `prints two widths with one swap`: printed 12 mm, prompt "Load the 24 mm cassette" visible, set loaded 24, Continue, queue empty. The fake saw exactly two jobs (two init commands followed by pages).
  - `keeps what did not print`: Stop at the prompt; after reload only the 24 mm entry is listed.
- [ ] **Step 2: Run** against a server you start on port 7745: `E2E_BASE_URL=http://localhost:7745 pnpm exec playwright test -c ./test/playwright.config.ts --project=chromium label-queue` — expect 2 passed.
- [ ] **Step 3: Write the docs**, then `git commit -m "test(labels): cover the print queue; document it"`

## Check by hand on the printer

Queue two 12 mm items from different templates and one 24 mm location. Expect one blank scrap per cassette, clean labels, and the prompt between widths.
