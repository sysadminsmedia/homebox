# Dashboard, Insurance, Warranty and Maintenance Overviews Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans (native execution, chosen by the orchestrator).

**Goal:** Add `/insurance` and `/warranties` overview pages, maintenance urgency summaries, and `/home` enhancements (recent switcher, quick links, server status), phone-first.

**Architecture:** One new read endpoint `GET /v1/coverage` returns every owned item with its insurance and warranty fields in one query (no N+1); both overview pages classify on the client with pure functions in `lib/overview/`. A new `onlyArchived` item-query flag powers "Recently Archived". Everything else is frontend.

**Tech Stack:** Go (ent, chi), Nuxt 4 / Vue 3, shadcn-vue components already in `components/ui`, vitest.

**Spec:** the feature scope in the task brief, summarised in the Global Constraints.

## Global Constraints

- Insurance page: stat cards insured count + total value, uninsured count + total value (server currency), percentage insured; tabs All / Insured / Uninsured; search; sort; rows link to `/item/{id}`.
- Warranty page: Expiring Soon (30 or 90 days), Active, Lifetime, Expired; expiration date, remaining days / status badge, link to item.
- Maintenance: Overdue, Upcoming, Completed summary cards; "Overdue" badge; compare `scheduledDate` with today when `completedDate` is empty.
- Home: Recently Added / Modified / Archived switcher; quick links to Maintenance, Warranties, Insurance; server status (online/unreachable, latency ms, manual refresh); overview server display name = hostname or custom, stored in localStorage only.
- Locale keys in `frontend/locales/en.json` only.
- Excluded: instance switching, API-token sign-in, self-signed cert guidance.
- Minimal edits to shared files. Dates stay `YYYY-MM-DD` strings; never `new Date("YYYY-MM-DD")`.

## Decisions

- "Owned item" = not a location, not archived, not sold (`soldDate` year >= 100 means sold). Same rule as the Value page.
- An item's value = `estimatedMarketValue ?? purchasePrice` for the whole record (same rule as the dashboard's Total Value; not multiplied by quantity).
- Percentage insured is by item count, floored (99.6% shows 99%), 0 when there are no items.
- Warranty precedence: lifetime, then no date (excluded), then expired (date < today), expiring (0..window days inclusive), active. A warranty is valid through its expiry date. Default window 90.
- Maintenance: `completedDate` set → completed; else `scheduledDate` < today → overdue; >= today → upcoming; none → unscheduled (legacy data only, classified but not shown). Counts cover all entries regardless of the list filter.
- Known difference: the backend's "Scheduled" filter also lists entries with a future `completedDate`; the cards count them as Completed, as the brief and the existing check badge do.
- A date is empty when it is missing, `""` or has a year below 1000. `toDateOnlyString` returns any `YYYY-MM-DD` string unchanged, so `lib/overview/dates.ts` makes its own year check and both warranty and maintenance use it.
- Phones keep the PWA suspended for days: `today` is a reactive local date (`toDateOnlyString(new Date())`) recomputed when `useDocumentVisibility` turns visible and on each data reload (shared `composables/use-today.ts`); the same event reloads coverage, maintenance and the status ping. The ping also re-runs on `online`/`offline`.
- "Recently Archived" orders archived items by `updatedAt` (there is no archive timestamp).
- `lib/overview` imports use relative or `~~` paths (vitest aliases only `@` and `~~`).
- Status ping must bypass the service worker's `NetworkFirst` API cache, or an offline server looks online.

## Review Focus

- Server unreachable while the PWA service worker holds a cached `/status`: card must say unreachable. (Task 6: unique `?ping=` URL excluded from runtime caching; verify regex in a test.)
- Items with no price at all: counted, contribute 0, shown without a value. (Task 3 test.)
- Date boundaries east/west of UTC and across DST: today is neither expired nor overdue. (Task 3 tests.)
- Another collection's items never appear in coverage. (Task 1 test.)
- Large inventories on a phone: lists render 50 rows at a time. (Tasks 4.)

---

### Task 1: Backend coverage report

**Files:** Create `backend/internal/data/repo/repo_coverage.go`, `repo_coverage_test.go`, `backend/app/api/handlers/v1/v1_ctrl_coverage.go`; modify `backend/app/api/routes.go` (next to `/value`); test in `backend/app/api/value_test.go` style in new `coverage_test.go`.

**Produces:**
```go
type CoverageItem struct {
  ID uuid.UUID `json:"id"`; Name string `json:"name"`; Quantity float64 `json:"quantity"`
  Value float64 `json:"value"`; Insured bool `json:"insured"`
  LifetimeWarranty bool `json:"lifetimeWarranty"`; WarrantyExpires types.Date `json:"warrantyExpires"`
}
type CoverageReport struct { Items []CoverageItem `json:"items"` }
func (r *EntityRepository) Coverage(ctx context.Context, gid uuid.UUID) (CoverageReport, error)
```
`GET /v1/coverage` (`HandleCoverageReport`, userMW), with swag annotations. One query loaded with `.Select(...).All(ctx)` (not `.Scan`: the date columns are nullable), `Select`ing only needed columns, filtered by group, `Archived(false)`, not a location type; ordered by name then id; dates converted with `types.DateFromDBTime`; sold rows skipped in Go; `Items` is `[]` never null.

- [ ] Failing tests `TestCoverage_Selection` (location, archived, sold, other-group excluded; legacy year-1 sold date included), `TestCoverage_Values` (estimate beats purchase price; estimate 0 stays 0; no estimate uses purchase price), `TestCoverage_Warranty` (insured, lifetime, expiry date round-trips as `2027-03-01`; an item with neither sold nor warranty date loads), `TestCoverageAPI` (200 with items; 401 without token)
- [ ] Run `go test ./internal/data/repo/ -run Coverage` → FAIL; implement; run → PASS
- [ ] Commit

### Task 2: `onlyArchived` item query and generated files

**Files:** `repo_entities.go` (`EntityQuery.OnlyArchived bool \`json:"onlyArchived"\``; when set, `entity.Archived(true)` and wins over `IncludeArchived`), `v1_ctrl_entities.go` (parse `onlyArchived`, `@Param` doc), `repo_entities_test.go` (`TestEntityRepository_QueryOnlyArchived`: returns only the archived item, with and without `IncludeArchived`); regenerate swagger (`~/go/bin/swag` + the Taskfile `swag` steps) and `frontend/lib/api/types/data-contracts.ts`; `frontend/lib/api/classes/items.ts` (`onlyArchived?: boolean`); create `frontend/lib/api/classes/coverage.ts` (`CoverageAPI.get()`), register as `api.coverage` in `lib/api/user.ts`.

- [ ] Failing test → implement → pass; regenerate and keep the diff to these changes; commit and push

### Task 3: Pure overview logic (TDD)

**Files:** Create `frontend/lib/overview/{dates,warranty,insurance,maintenance,recent,server-name}.ts` and matching `*.test.ts` (dates covered through warranty/maintenance tests).

**Produces:**
```ts
dateOrEmpty(value: Date|string|null|undefined): string             // "" for missing or year < 1000
daysBetween(today: string, date: string): number | null            // calendar days, UTC arithmetic
warrantyStatus(item, today, windowDays): { kind: "lifetime"|"expiring"|"active"|"expired", days: number|null } | null
groupWarranties(items, today, windowDays): Record<Kind, Row[]>     // expiring/active soonest first, expired most recent first, lifetime by name
insuranceSummary(items): { insuredCount, insuredValue, uninsuredCount, uninsuredValue, percentInsured }
filterInsurance(items, { tab: "all"|"insured"|"uninsured", q, sort: "desc"|"asc"|"name" }): CoverageItem[]
maintenanceUrgency(entry: {completedDate, scheduledDate}, today): "completed"|"overdue"|"upcoming"|"unscheduled"
urgencyCounts(entries, today): Record<Urgency, number>
recentQuery(mode: "added"|"modified"|"archived"): ItemsQuery       // page 1, pageSize 5, desc; createdAt | updatedAt | updatedAt+onlyArchived
serverDisplayName(pref: {mode:"hostname"|"custom", name:string}, hostname: string): string  // blank custom name shows "Homebox", never the hostname
```
- [ ] Failing tests with the boundaries: days -1 expired, 0 expiring, 90 expiring, 91 active (and 30/31 with window 30); lifetime with a past date is lifetime; scheduled yesterday overdue, today upcoming; `0001-01-01` is empty both as a warranty expiry (no warranty row) and as a completion date (not completed); DST span `2027-03-13`→`2027-03-15` = 2; summary with unpriced items; 199/200 insured = 99; empty list = 0
- [ ] Implement; `pnpm vitest --run --config test/vitest.config.ts lib/overview` → PASS; commit

### Task 4: Insurance and warranty pages

**Files:** Create `composables/use-coverage.ts` (load on mount, `failed`, retry, debounced reload on `EntityMutation`, currency formatter, reload on becoming visible), `composables/use-today.ts`, `components/Overview/ItemList.vue` (rows linking to items, 50 at a time with "Show more", resets when the filter changes; `#meta` slot per row), `pages/insurance.vue`, `pages/warranties.vue`; modify `layouts/default.vue` (two nav entries after Maintenance), `locales/en.json` (`menu.insurance`, `menu.warranties`, `insurance.*`, `warranty_overview.*`).

Follow `pages/value.vue` for loading/error states and cards; tabs are buttons with `aria-pressed` and counts in a `flex flex-wrap` row (`ButtonGroup` is `inline-flex` and does not wrap).

- [ ] Build pages; lint and typecheck; commit and push

### Task 5: Maintenance urgency

**Files:** `components/Maintenance/ListView.vue`, `en.json` (`maintenance.urgency.*`).

Second fetch with status "both" (same item-scoped or global call) feeds three compact cards in a `grid-cols-3` row at every width, above the existing stat cards; the cards are hidden if that fetch fails; a single `refresh()` reloads list and summary and replaces every `refreshList` use. Entries classified overdue get a `destructive` Badge "Overdue" and a destructive card border.

- [ ] Implement; lint, typecheck; commit

### Task 6: Home enhancements

**Files:** `pages/home/index.vue`, `pages/home/table.ts` (`itemsTable(api, mode: Ref<RecentMode>)`, `watch: [mode]`, uses `recentQuery`), create `components/Home/QuickLinks.vue`, `components/Home/ServerStatus.vue`, `lib/overview/ping.ts` (+ test), `nuxt.config.ts` (runtime caching `urlPattern: API_CACHE_PATTERN`), `en.json` (`home.*`).

`ping.ts`: exports `API_CACHE_PATTERN = /\/api\/v\d+(?!\d|\/status\?ping)/` (imported by `nuxt.config.ts` and the test), `pingUrl(now: number): string` = `route("/status", { ping: now })` from `../api/base/urls`, and `ping(fetchFn, clock): Promise<{online: boolean, latencyMs: number|null}>`; online only for an OK JSON response with `health === true`; `cache: "no-store"`, 10 s timeout. Test with `overrideParts(..., "/homebox/")` that the URL carries the sub-path, that it is not matched by `API_CACHE_PATTERN` while `/api/v1/status` and `/api/v1/entities` are; rejection/500/non-JSON → offline.

ServerStatus shows name, online/unreachable dot+text, latency, refresh button, and a settings popover (hostname vs custom name) stored under `homebox/overview-server-name`.

- [ ] Failing ping test → implement → pass; lint, typecheck; commit and push

### Task 7: Verification

- [ ] `pnpm lint:ci`, `pnpm typecheck`, `pnpm vitest --run --config test/vitest.config.ts lib`, API client tests against a locally built server on :7745 (kill by PID; never `task test:ci`), `cd backend && go test ./...`
- [ ] `pnpm build`, serve through the Go binary, headless Playwright smoke at a 390px viewport: `/home`, `/insurance`, `/warranties`, `/maintenance` with seeded data, asserting no horizontal overflow (`scrollWidth <= clientWidth`); `scanner-camera` spec's "Quick Statistics" heading still present
