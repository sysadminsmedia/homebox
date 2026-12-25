# Mobile Item Actions & Bulk Operations Implementation Plan

**Goal:** Close item-action and bulk-management gaps in the PWA on phones: touch-visible quantity buttons, one-tap archive/restore, bulk archive/restore, a bottom bulk action bar, and "select all N matching".

**Architecture:** The backend `PATCH /v1/entities/{id}` learns an optional `archived` field (today `EntityPatch` has none, so such a patch is silently ignored). On the frontend, pure selection helpers live in `lib/item-selection.ts`, the bulk mutations in `composables/use-item-bulk-actions.ts` (shared by the existing dropdown and the new bar), and `data-table.vue` (common parent of card and table view) owns selection state and renders the bar.

**Tech Stack:** Go (ent), Nuxt 4 / Vue 3, TanStack Table v8, vitest, Playwright.

## Global Constraints

- No instance switching, API-token sign-in/keychain, self-signed cert guidance, or browser-impossible APIs.
- Bulk mutations run sequentially (SQLite lock contention).
- New copy goes in `frontend/locales/en.json` only; keep shared-file edits minimal.

## Review Focus

- Selection must never silently point at different items after a search/filter/refresh (rows are keyed by index today) → `getRowId` + prune (Tasks 2-3).
- "Select all matching" must use the query that produced the visible results, not half-typed filters, and be discarded if results change while loading (Task 3, 4).
- Search results can include locations; a bulk delete of "all matching" must say so in its confirmation (Task 2).
- `api.items.patch/delete` report HTTP errors as `{error}` rather than throwing; partial failures must be counted and reported (Task 2).
- Archiving from the header while the edit form is open would be undone by the form's save → action hidden on the edit route (Task 5).

---

### Task 1: Backend `archived` patch

**Files:** `backend/internal/data/repo/repo_entities.go` (`EntityPatch`, `Patch`), `backend/internal/data/repo/repo_entities_test.go`, all generated spec files (every command of `task swag`: `go run github.com/swaggo/swag/cmd/swag@v1.16.6 init`, `swagger2openapi` json + yaml, and the four copies into `docs/public/api/`; `task` itself is not installed), `frontend/lib/api/types/data-contracts.ts`, `frontend/lib/api/__test__/user/items.test.ts`

- [ ] Failing Go test `TestEntityRepository_PatchArchived`: patch `Archived: &true` → `GetOne(...).Archived == true`; patch with only `Quantity` → still true; patch `&false` → false; name, parent and tags unchanged.
- [ ] Add `Archived *bool \`json:"archived,omitempty" extensions:"x-nullable,x-omitempty"\``; in `Patch`, `if data.Archived != nil { q.SetArchived(*data.Archived) }`; add span attribute `patch.archived.set`.
- [ ] Regenerate swagger + TS types (only the `archived` additions in the diff); add API integration test (patch archived, read back, excluded from default `getAll`).
- [ ] `go test ./...`; commit; push.

### Task 2: Selection helpers and bulk actions

**Files:** Create `frontend/lib/item-selection.ts`, `frontend/lib/item-selection.test.ts`, `frontend/composables/use-item-bulk-actions.ts`; modify `table/data-table-dropdown.vue`, `components/Item/View/ItemChangeDetails.vue`, `components/ui/dialog-provider/utils.ts` (`onDone` param), `locales/en.json`.

**Produces:**
- `getSelectedItems(table: Table<EntitySummary>): EntitySummary[]`: `table.options.meta?.allMatching?.()` if non-null, else selected row originals.
- `pruneSelection(selection: Record<string, boolean>, ids: string[]): Record<string, boolean>` (same object when nothing is dropped).
- `needsArchiveChange(items: EntitySummary[], archived: boolean): EntitySummary[]`
- `countLocations(items: EntitySummary[]): number`
- `runSequentially<T>(values: T[], fn: (v: T) => Promise<{ error?: unknown }>): Promise<{ succeeded: number; failed: number }>`: one at a time, counts `{error}` and thrown errors, keeps going.
- `useItemBulkActions()` → `{ busy, setArchived(items, archived), deleteItems(items), changeLocation(items, onDone), changeTags(items, onDone) }`; `setArchived`/`deleteItems` resolve `true` when a mutation ran. `busy` is module-shared so two bulk runs can't overlap.

- [ ] Failing vitest tests for each helper (including: no overlap between `fn` calls; failure in the middle does not stop the loop; prune identity).
- [ ] Implement helpers, run tests.
- [ ] Composable: archive/restore patches `{id, archived}` only for items that need it; confirmation (with count) when more than one; success toast with count or "N of M failed" toast. Both the archive and delete confirmations carry the count and, if any, the number of locations (the archive one also says archived locations are hidden from search and the home page); a single selected location is confirmed too.
- [ ] Dropdown: every `multi` action uses `getSelectedItems(props.table)` (CSV/JSON take `EntitySummary[]`); add Archive / Restore entries (shown when at least one item needs it; works for single rows too); delete goes through the composable; duplicate runs through `runSequentially` under `busy`, counts `{error}`, and asks for confirmation with the count when all-matching is active; "View items" and "Create maintenance entry" (one unthrottled request per item) hidden while all-matching is active.
- [ ] `ItemChangeDetails.vue`: `save()` loops with `runSequentially` while holding the shared `busy`; one summary toast (success or "N of M failed"), no per-item toasts; then calls `params.onDone()` itself (so dismissing the dialog mid-save still resets selection and refreshes) and closes the dialog. Callers drop their `onClose` success toasts. Save is disabled while `busy`, and `changeLocation`/`changeTags` don't open the dialog while `busy`.
- [ ] Commit; push.

### Task 3: Bulk action bar and select all

**Files:** Create `table/bulk-action-bar.vue`; modify `table/data-table.vue`, `table/data-table-controls.vue` (selected count), `table/card-view.vue` + `table/columns.ts` (badge count), `../pagination.ts`.

**Produces:** `Pagination.fetchAllMatching?: () => Promise<EntitySummary[] | null>` (null = failed, already toasted).

- [ ] `data-table.vue`: `getRowId: row => row.id`; prune selection when `data` changes; `allMatching = ref<EntitySummary[] | null>(null)` exposed via `meta.allMatching`, cleared synchronously inside `onRowSelectionChange` (not by a watcher, which would wipe what `selectAll` just set) and on `data` change. `selectAll()`: without external pagination `table.toggleAllRowsSelected(true)`; with it, await `fetchAllMatching()`, drop the result if `data` or selection changed meanwhile, else select page rows and set `allMatching`.
- [ ] Bar (rendered when not `disableControls` and selection non-empty): `fixed inset-x-0 bottom-0 z-30` (the layout's `overflow-hidden` rules out `sticky`), safe-area padding, `max-w-xl` centred, `role="region"` with label, plus an in-flow spacer. Row 1: selected count, "Select page", "Select all N [matching]" (when selected < total), Clear. Row 2: Move, Tag, Archive, Restore (each when applicable), Delete; `min-h-11` targets; disabled while `busy`.
- [ ] After a successful action: reset selection and expansion, emit `refresh`.
- [ ] Lint + typecheck; commit; push.

### Task 4: Search page "all matching"

**Files:** `frontend/pages/search.vue`

- [ ] In `search()`, after a successful response remember a closure over the exact `searchOptions`, image and ROI used; `fetchAllMatching` re-runs it with `page` and `pageSize` omitted (backend then returns everything). Add to the `pagination` proxy. Error → toast `items.toast.failed_search_items`, return null.
- [ ] Commit; push.

### Task 5: Item detail page

**Files:** `frontend/pages/item/[id]/index.vue`, `locales/en.json`

- [ ] Quantity buttons: `size-11` by default, `size-8` and reveal-on-hover only under `[@media(hover:hover)]` (also revealed on focus-within).
- [ ] `setArchived(archived: boolean)`: patch `{id, archived}`, assign `item.value`, success/error toast, in-flight guard.
- [ ] More-actions item "Archive" / "Restore from Archive"; banner (`role="status"`, archive icon, Restore button) while `item.archived`. Both mutation controls hidden on the `/edit` route (banner text stays).
- [ ] Commit; push.

### Task 6: Browser test and verification

**Files:** Create `frontend/test/e2e/mobile-item-actions.browser.spec.ts`

- [ ] Phone viewport with touch (`390x844`, `hasTouch`): register, create >12 items via API; detail page: quantity buttons have opacity 1, archive → banner → restore; search page: select one card → bar → select all N matching (assert the count shows N, not the page size) → archive → confirm → no results; include archived → select all → restore.
- [ ] `pnpm lint`, `pnpm typecheck`, vitest (server on :7745, run by hand, killed by PID), `go test ./...`, golangci-lint, the new spec in chromium and webkit.
