# Box Finder Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans. Steps use checkbox (`- [ ]`) syntax.

**Goal:** A `/box-finder` page that scans the rear camera for a chosen container's label among many, signals a match unmistakably, and lists what is inside it.

**Architecture:** Pure, unit-tested logic in `frontend/lib/box-finder/` (target parsing/matching, sighting debounce, feedback preferences); browser effects in composables (camera + decoding, sound/vibration/torch); one page and a few small components. Decoding reuses `workers/barcode-detector.ts` (zxing-wasm ponyfill) with a new `configure` message for extra formats, and falls back to `@zxing/library` on the main thread. No backend changes.

**Tech Stack:** Nuxt 4 (SPA), Vue 3, `barcode-detector`, `@zxing/library`, Web Audio, Vitest, vue-i18n.

**Spec:** the task brief (parent orchestrator): target selection incl. query params from item/location pages; continuous multi-code scanning (QR, DataMatrix, 1D); distinct non-target vs. match feedback (sound with volume 0-100% and mute, screen-edge flash, `navigator.vibrate`, torch pulse); settings panel with test buttons persisted in `localStorage`; matched container contents linking to item pages; unit tests and `en.json` keys.

## Global Constraints

- `vibrate` and `torch` are always feature-detected; iOS Safari must never throw.
- No instance switching, API-token sign-in, cert guidance, or other non-PWA features. No new dependencies.
- Keep edits to shared files minimal. Only `en.json` among locales.
- Flashing (screen and torch) stays under 3 flashes per second; honour `prefers-reduced-motion` with a steady border.

## Review Focus

1. A scanned product barcode or unrelated code whose digits equal the asset number (`12`, or a bare `000012`) must not match asset `000-012` (Task 1).
2. A code that stays in view must celebrate once, not on every frame; it celebrates again only after being unseen for 3 s (Task 2).
3. Corrupt or out-of-range stored settings (`volume: 900`, non-JSON) fall back to clamped defaults (Task 2).
4. Changing target while the previous target's lookup is in flight must not apply the stale result (generation counter in the page; Task 5 manual check).
5. Leaving the page or backgrounding the app mid-pulse leaves the torch off and the camera released (`cancel()` + `stop()`; Task 4).

---

### Task 1: Target matching (`lib/box-finder/target.ts`, `target.test.ts`)

**Produces:**
```ts
export interface BoxTarget { entityIds: string[]; assetIds: string[]; codes: string[] }  // assetIds normalised ("12"), ids lowercased
export function gtinKeys(value: string): string[]                   // [] unless 8/12/13/14 digits; leading zeros stripped, plus UPC-E expansion for 8 digits starting 0/1
export function emptyTarget(): BoxTarget
export function normalizeAssetId(value: string): string | null      // "000-012"|"#12"|"12" -> "12"; zero / non-digits -> null
export function assetIdFromLabel(value: string): string | null      // scanned raw text: only "#…" or /^\d{3}-\d{3,}$/ (ids past 999,999 print as 123-4567)
export function assetIdFromInput(value: string): string | null      // typed text: the label forms plus bare 6 digits
export function parseEntityUrl(raw: string): { kind: "entity"; id: string } | { kind: "asset"; id: string } | null
export function matchesTarget(raw: string, target: BoxTarget): boolean
export function isBoxCodeField(name: string): boolean               // "Box Code", "box_code", "BoxCode"
```
Rules:
- `parseEntityUrl` uses `parseScanResult` (or a leading `/`) and matches `/(item|location|a)/<id>/?` at the END of the pathname (subpath installs). It also returns `sameOrigin: boolean`.
- `/item` and `/location` URLs match by entity id from any origin (UUIDs are unambiguous). `/a/<n>` matches from a foreign origin only in the canonical `000-012` form that HomeBox prints; short forms only same-origin. Residual risk, documented in the PR: a label from a second HomeBox instance with the same asset number.
- Any scanned text also matches `codes` (trimmed, case-insensitive, or intersecting `gtinKeys`, so UPC-A/UPC-E reported as EAN-13 still match), a bare entity UUID in `entityIds` (the label editor's `id` barcode source), or `assetIdFromLabel` in `assetIds`.
- Labels encoding only the entity name, location path or serial number are not supported (not unique); typing that text as a code still matches it verbatim.

- [ ] Write tests: URL forms incl. subpath and uppercase; `#12`, `000-012` match asset `12`, bare `12` and `000012` do not (but typed `000012` parses); `123-4567`; `000-000` never; bare UUID matches; foreign-origin `/a/12` no, `/a/000-012` yes; `012345678905` matches scanned `0012345678905`, typed `01234565` matches `0012345000065`; code match ignores case/space; `isBoxCodeField` variants and `"Box Color"` false.
- [ ] Run `pnpm exec vitest --run --config ./test/vitest.config.ts lib/box-finder` → FAIL; implement; → PASS. Commit.

### Task 2: Preferences and sighting debounce (`lib/box-finder/preferences.ts`, `sightings.ts`, tests)

**Produces:**
```ts
export interface FeedbackPrefs { sound: boolean; volume: number; flash: boolean; vibrate: boolean; torch: boolean }
export const DEFAULT_PREFS: FeedbackPrefs = { sound: true, volume: 80, flash: true, vibrate: true, torch: true }
export const PREFS_KEY = "homebox:boxFinderFeedback"
export function parsePrefs(raw: string | null): FeedbackPrefs        // per-field validation, volume clamped+rounded 0..100
export class SightingTracker {
  constructor(forgetAfterMs = 3000, minTickGapMs = 400)
  observe(codes: { value: string; isMatch: boolean }[], now: number): "match" | "other" | null
  checkedCount: number                       // distinct non-target values since reset
  reset(): void
}
```
`observe`: all matching values share ONE key (a box carrying a QR and a Code 128 celebrates once); otherwise the key is the value. A key is "new" if unseen for `forgetAfterMs`; every observed value refreshes its timestamp. Returns `"match"` if any new value is a match; else `"other"` if any new non-match and last tick is ≥ `minTickGapMs` ago; else null.

- [ ] Tests (bad JSON, `volume: 900` → 100, `"yes"` booleans ignored; once per sighting; two different matching values → one "match"; re-fires after 3 s; match beats other; tick gap) → FAIL → implement → PASS. Commit.

### Task 3: Target resolution and contents (`lib/box-finder/resolve.ts`, `resolve.test.ts`)

**Consumes:** Task 1. **Produces:**
```ts
export type TargetRef = { type: "entity"; id: string } | { type: "asset"; assetId: string } | { type: "code"; code: string }
export interface ResolvedTarget { target: BoxTarget; containers: EntityRef[]; contents: EntitySummary[] }  // EntityRef = {id,name,isLocation,assetId}
export function resolveTarget(api: BoxFinderApi, ref: TargetRef): Promise<ResolvedTarget>                   // throws on API error
export function originOptions(item: EntityOut): TargetRef[]                                                  // for ?item= launches
export function findBoxCode(entity: Pick<EntityOut,"fields">): string | null
```
`BoxFinderApi` = the subset `items.get/getAll/fields`, `assets.get` of the user API (so tests pass a fake). `ResolvedTarget` also carries `notFound: boolean` (nothing in the inventory matched the ref).

- **Every call checks `error`** (`Requests` returns `{error:true}`, it does not throw) and `resolveTarget` throws.
- **Never send an empty filter.** `route()` drops empty arrays and the backend then skips the predicate, returning the whole inventory. Every `getAll` with `parentIds`, `parentItemIds` or `fields` is skipped when its list is empty. The fake api in tests behaves the same way (empty filter → everything) and a test asserts an unknown code yields no entity ids and no contents.
- `entity`: get entity; identifiers = id, asset id, its Box Code. Contents = `getAll({parentIds:[id]})` + child locations (`children`) for a location, `getAll({parentItemIds:[id]})` for an item, **excluding children that have their own `location`** (stored elsewhere).
- `asset`: `assets.get`; every returned entity contributes id; assetIds includes the number; containers expanded as above; a returned item with no children is listed itself in contents. Zero entities → `notFound`.
- `code`: `codes=[code]`. Field names from `items.fields.getAll()` filtered by `isBoxCodeField`; stored values from `getAllValues` matched case-insensitively; if any, `getAll({fields})` once for items and once with `isLocation: true`. Only matched **locations** contribute entity ids and asset ids. Items carrying the code never do (their label seen loose, e.g. a camera that owns a lens child, is not the box; a box modelled as an item is found by its code text, or by targeting it as an entity). Matched items that have children are listed in containers for display; contents = matched items + container children, de-duplicated by id. **Only if nothing carries the Box Code** and `assetIdFromInput(code)` parses, do the asset lookup (so a numeric Box Code never drags in an unrelated asset).
- Archived entities stay excluded, as on the location and item list pages.
- `originOptions(item)`: in order, deduped: Box Code → `code`; its container (`item.locationId ? item.location : item.parent ?? item.location`) → `entity`; itself → `entity`.

- [ ] Tests with a fake api for each branch, including case-insensitive box code and the loose-item rule → FAIL → implement → PASS. `ItemsQuery` gains `isLocation?: boolean`. Commit.

### Task 4: Camera scanning and feedback composables

**Files:** `workers/barcode-detector.ts` (add `{type:"configure", formats}` → new detector, probe with a 1x1 `ImageData` so a wasm load failure surfaces, reply `{type:"configured"}` or `{type:"error"}`), `composables/use-box-camera.ts`, `composables/use-box-feedback.ts`, `components/BoxFinder/*` none yet.

**Produces:**
```ts
useBoxCamera(video: Ref<HTMLVideoElement|undefined>, onCodes: (values: string[]) => void)
  => { error, isStarting, isScanning, hasTorch, canSwitch, start(), stop(), switchCamera(), setTorch(on: boolean): Promise<void> }
useBoxFeedback(setTorch, hasTorch)
  => { prefs, canVibrate, flash: Ref<"match"|"other"|null>, audioReady: Ref<boolean>, unlockAudio(), match(), other(), test(kind: "sound"|"vibrate"|"flash"|"torch"), cancel() }
```
- Formats: `qr_code, data_matrix, code_128, code_39, code_93, codabar, itf, ean_13, ean_8, upc_a, upc_e`.
- Loop: one frame in flight, ≥100 ms apart, `createImageBitmap(video)`. Worker init failure or 4 s timeout → main-thread fallback (show a "starting scanner" state meanwhile; it is the normal path offline, since the wasm comes from a CDN): `MultiFormatReader` + `HTMLCanvasElementLuminanceSource` + `HybridBinarizer` (0.21.3 has no `decodeFromCanvas`) with the same formats and TRY_HARDER. It reads one code per pass, so passes rotate through the full frame and four overlapping 60% tiles (one region per 120 ms) so a neighbouring label cannot permanently mask the target.
- `<video muted playsinline autoplay>`.
- Session counter so stale async starts stop their own tracks. Visibility hidden → stop; visible → start.
- Torch: `track.getCapabilities?.()?.torch`; `applyConstraints({advanced:[{torch}]})` in try/catch.
- Sound: one `AudioContext` (`webkitAudioContext` fallback), created/resumed from `unlockAudio()` on the page's `pointerup`/`touchend`/`click`/`keydown` (iOS does not treat touch `pointerdown` as activation) and inside the Test button handler; resume whenever `state !== "running"` (iOS uses `interrupted`). The page shows "Tap to enable sound" while sound is on and `audioReady` is false (deep link, reload). gain = volume/100; match = rising 3-note chime, other = 40 ms soft tick at 35% gain.
- Vibrate only if `typeof navigator.vibrate === "function"`: match `[200,80,200,80,400]`, other `20`.
- Match also: `flash = "match"` for 1.8 s, torch pulses 3× (200 ms on / 200 ms off). `match()` calls `cancel()` first, so effects never overlap (stays ≤3 flashes/s).
- Other: a brief neutral edge (`flash = "other"`, 250 ms, no torch) so a muted iPhone still shows that a label was read. Ignored while a match effect is running.
- `cancel()` clears timers, torch off, vibrate(0).
- All `localStorage` access in try/catch.

- [ ] Implement; `pnpm run lint` and `pnpm run typecheck` pass. Commit.

### Task 5: Page, components, entry points, i18n

**Files:** create `pages/box-finder.vue` (layout `empty`, auth), `components/BoxFinder/{TargetPicker,SettingsPanel,MatchPanel,FlashOverlay}.vue`; modify `pages/item/[id]/index.vue`, `pages/location/[id]/index/index.vue` (one button each), `components/App/ScannerModal.vue`, `components/Scanner/{ARControls,ARView}.vue` (one button), `layouts/default.vue` (nav entry), `locales/en.json` (`box_finder.*`, `menu.box_finder`).

- Query: `?item=<id>` (uses `originOptions`, chips to switch), `?location=<id>`, `?asset=<id>`, `?code=<text>`. Picking a target does `router.replace` with the matching query so Back from an item page restores it.
- TargetPicker: one input ("Box code, asset ID, or location name"); matching locations (`useFlatLocations` + `filterLocations`) plus "Use “X” as box code / asset ID".
- While a target is resolving, scanned codes are ignored (no false "other" ticks). If resolving fails, scan against the identifiers known from the ref itself and show a retry.
- A generation counter discards stale resolutions; `SightingTracker.reset()` on target change.
- A "checked N" counter of non-target labels, and a "nothing in your inventory matches" note when `notFound` (scanning still matches the code text).
- MatchPanel: bottom sheet on first match: container name(s), contents linking `/item/<id>` (or `/location/<id>`), empty state, dismiss. Status text is `aria-live`.
- SettingsPanel: switches for sound/flash/vibration/torch, volume range 0-100, test buttons; unsupported vibrate/torch show a note and no control; iOS silent-switch hint under sound.

- [ ] Implement; lint, typecheck, unit tests, `pnpm build` pass. Exercise in a browser with a stubbed camera stream (as `test/e2e/scanner-camera.browser.spec.ts` does) and add `test/e2e/box-finder.browser.spec.ts`: a QR of the target location URL → match panel lists the item, and a run with `navigator.vibrate` and `getCapabilities` removed throws nothing. The camera stub is private to the scanner spec, so copy a minimal one. Commit and push.

**Known limitation (documented in the PR):** `middleware/auth.ts` keeps only the pathname across sign-in, so a deep link opened signed-out loses its query. Not changed (shared auth code).

## Amendments from plan approval

- `parseEntityUrl` also returns `sameOrigin`.
- The "own `location`" exclusion applies only to `parentItemIds` results, never to `parentIds` ones.
- An `entity` target adds its Box Code only for locations and for items that have children.
- `originOptions(item, hasChildren)` puts the item itself first when it has children.
- Asset targets fetch each entity with `items.get` (fields and children); `children ?? []`.
- The fallback's full-frame pass is downscaled so a whole rotation stays well under the 3 s forget window.

## Changes after merging the managed Box Code feature (#36)

`main` gained a managed `Box Code` / `Box Code Raw Value` field pair, per-device label rules and a matching mode. These replace the plan's own conventions:

- Only the exact field names count; lookup is `findByCodes` from `lib/box-code/match`.
- `BoxTarget.rawValues` holds the recorded label payloads; `matchesTarget` also reads scanned labels through the label rules, honouring the matching mode (`code` ignores recorded values, `strict` ignores rules; a label that is literally the code always counts).

## Changes from browser testing

- ZXing's JavaScript reader misses some sharp QR codes, so the fallback varies resolution and orientation as well as region.
