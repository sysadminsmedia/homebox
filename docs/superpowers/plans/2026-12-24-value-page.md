# Value Page Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A "Value" page in the Homebox sidebar that replaces the separate resale dashboard site, computed from live inventory.

**Architecture:** One endpoint (`GET /v1/value`) returns every counted item as a flat record, plus the location and tag trees and the valuation history. The page filters and aggregates in the browser, in a pure TypeScript module ported from the old dashboard's script. A daily background task records the history.

**Tech Stack:** Go, Ent, goose (SQLite and Postgres), Nuxt 4 / Vue 3, Vitest, Playwright. No new dependencies.

## Design

### What you get

A sidebar entry **Value**, below Home, opening `/value`:

```
Value
Private-sale estimates before selling fees. Vehicle values are gross, before loans.

[ Total value ] [ Household ] [ Vehicles ] [ Item records · valued n / m ]

Inventory detail     Scope ▾  Location ▾  Tag ▾  Sort ▾  [Search]  [Clear] [Export CSV]
Filtered value $…    n matching records
| Item | Location | Tags | Qty | Est. value | As of |          25 per page

[ Value by location  (drill down) ]   [ Value by tag  (drill down) ]

Valuation history:  date · total · records · household
```

It is per collection, live, and behind the normal Homebox login.

### What counts

- Only items (not locations) that are **not archived and not sold**. Skipping sold items is my call; the old dashboard's rule is unknown.
- The value is the item's **estimated market value** for the whole record. It is never multiplied by quantity and never falls back to purchase price.
- A blank estimate is "not valued", not zero. It counts in "item records" but not in "valued".
- An item is a **vehicle** if any of its tags, or any ancestor of them, is marked "Counts as a vehicle". Everything else is household.
- The Home page's "Total value" is left as it is. It falls back to purchase price and includes sold items, so it will differ from this page.

### Approaches

| | Approach | Trade-off |
|---|---|---|
| **Chosen** | Server returns flat records; browser filters and totals | Ports your dashboard's behaviour closely and filters instantly. Sends the whole inventory in one response, which is fine at about 1,000 items and would need paging at tens of thousands. |
| Rejected | Server filters, totals and pages | Scales further, but every filter change is a request and the drill-down rules move into SQL. |
| Rejected | Browser uses the existing item APIs | No backend work for the table, but it pages through the list and resolves locations item by item. |

**Valuing stays outside Homebox.** Whatever writes estimates today keeps doing so (Homebox's MCP tools already support it). Homebox does no price research.

**Vehicle setting.** A flag on the tag, not a setting on the collection that points at a tag. It works per collection all the same, survives renames and export/import, and needs no cleanup when a tag is deleted.

**History.** At most one automatic point per collection per month. A daily task creates it and keeps it current until the month ends, so a mistake such as a not-yet-marked vehicle tag corrects itself. Imported points are never overwritten by the task.

**History and restores.** Importing a collection backup never deletes history. Points in the archive are added for dates the collection does not already have. (Without this, restoring a backup made before this feature would silently erase the history.)

### Not included

Price research in Homebox, charts beyond the bars and history list, filters saved in the URL, translations other than English (the rest come through the normal translation flow), and an MCP tool for history.

## Global Constraints

- Sidebar label and page title: `Value`. Route: `/value`.
- 25 table rows per page. Default sort: value, high to low. Unvalued items sort last in both value orders.
- UI strings go in `frontend/locales/en.json` only, under `value.*` and `menu.value`.
- Currency formatting uses the collection's currency via the existing formatters.
- Schema changes ship goose migrations for both `sqlite3` and `postgres`, named `20261226000000_add_value_page.sql`.
- `task` and `swag` were not on the PATH when this plan was reviewed. Before Task 1, install Task (`go install github.com/go-task/task/v3/cmd/task@latest`) and run `task setup`.
- Response fields that can be absent are Go pointers tagged `extensions:"x-nullable"`. Without the tag the type generator makes them required and non-null.
- Never commit real inventory data (names, values, history figures) to the repo. Tests use made-up data.

## Review Focus

1. Item, tag or location names starting with `=`, `+`, `-` or `@` must not run as formulas in the exported CSV (Task 5).
2. An item with no location, no tags, or a location override under a parent item must still appear once, in the right group (Tasks 2 and 5).
3. Updating a tag without sending `isVehicle` (MCP, older clients) must not clear the flag (Task 1).
4. An empty or completely unvalued collection shows zeros and an empty state, and records no history (Tasks 4 and 6).
5. Restoring a backup over a collection that has history must not lose any of it (Task 1).

---

### Task 1: Schema, vehicle flag, and export/import

**Files:**
- Modify: `backend/internal/data/ent/schema/tag.go`, `group.go`
- Create: `backend/internal/data/ent/schema/value_snapshot.go`
- Create: `backend/internal/data/migrations/{sqlite3,postgres}/20261226000000_add_value_page.sql`
- Modify: `backend/internal/data/repo/repo_tags.go`
- Modify: `backend/internal/core/services/service_exports.go` (`exportTables`)
- Test: `repo_tags_test.go`, `service_exports_test.go`, `backend/internal/data/migrations/value_page_test.go`

**Interfaces produced:**
- Column `tags.is_vehicle` (bool, not null, default false).
- Table `value_snapshots`: `BaseMixin`, `GroupMixin{ref: "value_snapshots", field: "group_id"}` (cascade on group delete), `date` string `YYYY-MM-DD`, `total` float, `household` float nullable, `item_count` int, `automatic` bool default false. Unique on (`group_id`, `date`). The SQLite migration declares both booleans as `bool`, which is how `boolColumns` detects them.
- `TagSummary.IsVehicle bool` (`isVehicle`) and `TagUpdate.IsVehicle *bool` (`x-nullable`), where nil means unchanged. `TagCreate` is not changed: no screen sets the flag at creation.

- [ ] **Step 1: Write failing tests.** `TestTagRepository_IsVehiclePreserved`: create a tag, set `IsVehicle: true`; update the name with `IsVehicle: nil` and assert still true; update with `false` and assert false. In the export round-trip test, assert that a flagged tag and one snapshot (including nil `household`) survive export then import. `TestImport_KeepsValueHistory`: a target with history imports (a) an archive with no `value_snapshots.json` and (b) one with an overlapping and a new date; existing rows are unchanged in both, and only the new date is added. A migration test runs `goose.Up` on an empty SQLite database (as in `embedding_test.go`) and then writes and reads a flagged tag and a snapshot through Ent.
- [ ] **Step 2: Run** `cd backend && go test ./internal/data/repo/ ./internal/core/services/ -run 'Vehicle|Export|Import'` and `go test ./internal/data/migrations/ -run ValuePage`. Expected: compile failure.
- [ ] **Step 3: Add the schema, run `task db:generate`, write both migrations, map the field in `repo_tags.go`.**
- [ ] **Step 4: Add `value_snapshots` to `exportTables`** with `pkCol: "id"`, `scope: "group_id = ?"`, `groupCols: []string{"group_id"}`, and two new `tableSpec` options: `keepOnWipe: true` (`wipeGroup` skips the table) and `mergeKey: "date"` (import skips a row whose date the group already has). `IsGroupReadyForImport` needs no change, since history is not wiped.
- [ ] **Step 5: Run** the Step 2 command. Expected: PASS.
- [ ] **Step 6: Commit** `feat(db): vehicle tag flag and valuation history table`

### Task 2: Value repository

**Files:**
- Create: `backend/internal/data/repo/repo_value.go`, `repo_value_test.go`
- Modify: `backend/internal/data/repo/repos_all.go` (`Value *ValueRepository`)

**Interfaces produced:**

```go
type ValueItem struct { ID uuid.UUID; Name string; Quantity float64; Value *float64; AsOf types.Date; LocationID *uuid.UUID; TagIDs []uuid.UUID }
type ValueLocation struct { ID uuid.UUID; ParentID *uuid.UUID; Name string }
type ValueTag struct { ID uuid.UUID; ParentID *uuid.UUID; Name, Color, Icon string; IsVehicle bool }
type ValueSnapshot struct { Date string; Total float64; Household *float64; ItemCount int }
type ValueReport struct { Items []ValueItem; Locations []ValueLocation; Tags []ValueTag; History []ValueSnapshot }
type ValueTotals struct { Total, Household, Vehicles float64; ItemCount, ValuedCount int }

func (r *ValueRepository) Report(ctx, gid uuid.UUID) (ValueReport, error)   // history oldest first
func Totals(items []ValueItem, tags []ValueTag) ValueTotals
func (r *ValueRepository) ImportSnapshot(ctx, gid uuid.UUID, s ValueSnapshot) error  // upsert by date, automatic=false
func (r *ValueRepository) RecordMonthly(ctx, gid uuid.UUID, now time.Time) error
```

JSON names are camelCase (`asOf`, `locationId`, `tagIds`, `parentId`, `isVehicle`, `itemCount`). "None" is an omitted field, never the all-zero UUID (which is truthy in JavaScript). Tag `Value`, `Household`, `LocationID` and `ParentID` `x-nullable`. Archived locations are still returned, so active items inside them keep their path.

- [ ] **Step 1: Write failing tests.**
  - `TestValueReport_ItemSelection`: archived, sold and location entities are absent; an item of another collection is absent; an item with the legacy `0001-01-01` sold date is present; a blank estimate gives `Value == nil`; an explicit 0 gives `0`.
  - `TestValueReport_Locations`: an item in a location; an item nested in an item (inherits the location); a nested item with its own location override (override wins); an item with none (nil); an item inside an archived location keeps it.
  - `TestValueTotals`: a tag under a flagged tag makes the item a vehicle; `Total == Household + Vehicles`; quantity 3 with value 10 counts 10; `ValuedCount` excludes nil and includes 0.
  - `TestValueRecordMonthly`: two runs in one month leave one automatic row holding the second run's date and figures; a run next month adds a second; with an earlier automatic row and an imported row dated today, the run returns no error and changes neither; no valued items records nothing.
- [ ] **Step 2: Run** `cd backend && go test ./internal/data/repo/ -run Value`. Expected: FAIL.
- [ ] **Step 3: Implement.** Load the collection's entities once (with type, parent, location and tag IDs) and resolve locations in memory, with the same rule as `resolveEntityLocation`: override first, else nearest location ancestor, bounded by `maxAncestorDepth`. No per-item queries. Sold means `sold_date` is set **and its year is at least 100**; older rows hold `0001-01-01` to mean no date. Dates are UTC. `RecordMonthly` first returns if a non-automatic row is dated today, then updates or creates the month's automatic row. Ent's upsert feature is not enabled, so both writes are a lookup then create or update inside a transaction.
- [ ] **Step 4: Run** the Step 2 command. Expected: PASS.
- [ ] **Step 5: Commit** `feat(api): value report and monthly snapshot repository`

### Task 3: API

**Files:**
- Create: `backend/app/api/handlers/v1/v1_ctrl_value.go`
- Modify: `backend/app/api/routes.go`
- Test: `backend/app/api/value_test.go`
- Regenerate: swagger docs, `docs/public/api/*`, `frontend/lib/api/types/data-contracts.ts`
- Create: `frontend/lib/api/classes/value.ts`; modify `frontend/lib/api/user.ts` and `frontend/lib/api/classes/tags.ts`

**Interfaces produced:**
- `GET /v1/value` returns `ValueReport`.
- `POST /v1/value/history` takes `ValueSnapshot`, returns 204. `date` must parse as `YYYY-MM-DD`; `total`, `household` and `itemCount` must be 0 or more; otherwise 4xx.
- Both use `userMW`, like the statistics routes.
- `api.value.get()` and `api.value.importSnapshot(snapshot)`.
- `api.tags.update(id, body: Omit<TagUpdate, "id">)` (it takes `TagCreate` today).
- The generator types `date` as `Date | string`; frontend code accepts both.

- [ ] **Step 1: Write failing tests** for: report is scoped to the caller's collection; unauthenticated gets 401; a bad date and a negative total are rejected; posting the same date twice leaves one row.
- [ ] **Step 2: Run** `cd backend && go test ./app/api/ -run Value`. Expected: FAIL.
- [ ] **Step 3: Implement** handlers with swagger annotations (tag `Value`) and register the routes.
- [ ] **Step 4: Run** `task swag typescript-types`, then add the API class, fix the `update` signature, and run `cd frontend && pnpm run typecheck`. Expected: PASS.
- [ ] **Step 5: Run** the Step 2 command. Expected: PASS.
- [ ] **Step 6: Commit** `feat(api): value report and history endpoints`

### Task 4: Monthly history task

**Files:**
- Modify: `backend/app/api/recurring.go`
- Test: `backend/app/api/value_test.go`

**Interfaces:** consumes `RecordMonthly`; produces `recordValueSnapshots(ctx context.Context, app *app, now time.Time)`.

- [ ] **Step 1: Write a failing test:** with two collections, one valued and one empty, only the valued one gets a row.
- [ ] **Step 2: Run** `cd backend && go test ./app/api/ -run ValueSnapshots`. Expected: FAIL.
- [ ] **Step 3: Implement** it over `Groups.GetAllGroups(ctx, uuid.Nil)`, logging and continuing on a per-collection error. Register `NewTask("value-snapshots", 24*time.Hour, …)`.
- [ ] **Step 4: Run** the Step 2 command. Expected: PASS.
- [ ] **Step 5: Commit** `feat: record valuation history monthly`

### Task 5: Filtering and aggregation logic

**Files:**
- Create: `frontend/lib/value/model.ts`, `model.test.ts`

The behaviour to port is in `~/Downloads/resale/Homebox _ Resale Dashboard_files/dashboard_6uRH.js`. Port it by ID rather than by name, and do not copy its private data or hard-coded site URL.

**Interfaces produced:**

```ts
type Filters = { q: string; scope: "all" | "household" | "vehicles"; locationId: string; tagId: string; sort: "desc" | "asc" | "name" | "date" }
type ValueGroup = { id: string; label: string; value: number; count: number; direct: boolean; color?: string }
buildIndex(report): Index                        // location paths, tag ancestor chains, vehicle set
filterItems(index, filters): ValueItem[]         // filtered and sorted
summarize(index, items): { total; household; vehicles; count; valued }
groupByLocation(index, items, locationId): ValueGroup[]   // sorted by value desc, then label
groupByTag(index, items, tagId): ValueGroup[]
toCsv(index, items, baseUrl): string
```

- [ ] **Step 1: Write failing tests** on a small made-up fixture:
  - A location or tag filter includes all descendants.
  - Search is case-insensitive over item name, location path, tag names and ancestor tag names.
  - `desc` and `asc` both put unvalued items last (compare with infinities, not `-1`). `name` is A to Z; `date` is newest first, undated last.
  - A tag or location whose parent is missing is treated as a root, and a parent cycle terminates.
  - Unfiltered location groups are at depth two (`Home / Garage`); items directly in a root group under the root; items without one under "No location".
  - With a location selected, groups are its children plus a "direct items" group.
  - Unfiltered tag groups are root tags including descendants; an item with two roots counts in both; untagged items are "Untagged".
  - With a tag selected, an item tagged both it and its child counts only under the child.
  - `summarize` agrees with the Task 2 totals cases.
  - CSV columns are `Name, Location, Tags, Quantity, Est. value, As of, Homebox link`; quotes are doubled; a text cell starting with `= + - @`, tab or CR gets a leading `'` (same set as `csv_formula.go`); number cells are left alone. The link keeps a sub-path `baseUrl` such as `https://host/homebox/`.
- [ ] **Step 2: Run** `cd frontend && pnpm exec vitest --run --config ./test/vitest.config.ts lib/value`. Expected: FAIL.
- [ ] **Step 3: Implement** `model.ts` with no Vue or network imports.
- [ ] **Step 4: Run** the Step 2 command. Expected: PASS.
- [ ] **Step 5: Commit** `feat(ui): value filtering and grouping logic`

### Task 6: Value page, sidebar, and vehicle checkbox

**Files:**
- Create: `frontend/pages/value.vue`, `frontend/components/Value/{ItemTable,Breakdown,History}.vue`
- Modify: `frontend/layouts/default.vue` (nav), `frontend/pages/tag/[id].vue` (edit dialog), `frontend/locales/en.json`
- Test: `frontend/test/e2e/value.browser.spec.ts`

**Interfaces:** consumes `api.value.get()`, Task 5's functions, `TagUpdate.isVehicle`.

Switching collection already reloads the whole page, so no handling for it is needed.

- [ ] **Step 1: Write a failing e2e spec** (register a new user in each test, so parallel browser runs do not share totals): the sidebar shows "Value" and it opens `/value`; create an item with an estimate, and it appears with that value and is included in the total; marking its tag "Counts as a vehicle" moves the value from Household to Vehicles.
- [ ] **Step 2: Run** `task test:e2e -- value`. Expected: FAIL.
- [ ] **Step 3: Add the sidebar entry** after Home: `to: "/value"`, icon `~icons/mdi/cash-multiple`, `menu.value`, an unused `id`.
- [ ] **Step 4: Build the page** as in the Design sketch, using existing `BaseContainer`, `StatCard`, `Table`, `Select` and `Currency` components. Declare `definePageMeta({ middleware: ["auth"] })`. Cards ignore filters. Item names link to `/item/{id}`. Tag chips are buttons, not `TagChip` (which links to the tag page). Chips and bar labels set the filter; "direct items", "No location" and "Untagged" bars are not clickable. Each breakdown has a "Parent" button when drilled in, and a hint that bars include sublocations or child tags, so tag bars can add up to more than the total. Unvalued rows and a missing household figure show `—`; check for null before `Currency`, which renders any empty amount as zero. Reka `SelectItem` rejects an empty value, so map "All" to a placeholder value. Build the CSV base URL from `useAppBase()` and `window.location.origin`. CSV downloads as `homebox-valuations.csv`. Include loading, error, empty and no-match states. On narrow screens the table scrolls sideways.
- [ ] **Step 5: Keep it current:** reload on `EntityMutation` and `TagMutation` through `onServerEvent`, debounced by 5 seconds so a bulk revaluation does not refetch continuously.
- [ ] **Step 6: Add the "Counts as a vehicle" checkbox** to the tag edit dialog, prefilled from the tag.
- [ ] **Step 7: Run** `task test:e2e -- value`, then `cd frontend && pnpm run lint:ci && pnpm run typecheck`, then `task go:lint go:test`, then `task test:ci` and `task test:ci:postgresql` (the only check of the Postgres migration). Expected: all pass.
- [ ] **Step 8: Check the page by hand** on desktop and phone widths, in a light and a dark theme.
- [ ] **Step 9: Add a short user docs page** for the Value page and the vehicle checkbox under `docs/src/content/docs/`.
- [ ] **Step 10: Commit** `feat(ui): add the Value page`

---

## Switching over (after deploy, on your instance)

1. Open your vehicles tag, edit it, and tick **Counts as a vehicle**.
2. Import the points listed under "valuation history" on the old dashboard, one `POST /api/v1/value/history` each, with your own API key. If your inventory is not your default collection, send its ID in the `X-Tenant` header.
3. Compare the Value page's totals with the old site. Differences should come only from changes since its last snapshot, or from sold or archived items.
   Do steps 1 to 3 before the month you deploy in ends: the automatic point is taken at startup, before the tag is marked, and corrects itself only within that month (re-importing that date also fixes it).
4. Turn off the step in your updater that publishes to the old site (leave the valuing itself running), then retire the site.

Steps 1, 2 and 4 touch your live instance and your own automation. They are yours to run, or to ask me to run with access.
