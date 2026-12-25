# Mobile Scanning and QR Label Sharing Implementation Plan

**Goal:** Close the scanning and QR-sharing gaps on phones: EAN-8, DataMatrix, plain Asset IDs, `/tag/` in AR, a torch toggle, a phone-sized scanner, and the OS share sheet for QR and printed labels.

**Architecture:** Frontend only. New pure modules under `frontend/lib/` hold every decision that can be unit tested (scan classification, torch, share). Components only wire them to the DOM.

**Tech Stack:** Nuxt 4 / Vue 3, `@zxing/library` (scanner dialog), `barcode-detector` 3.2.6 (AR worker), vitest.

## Global Constraints

- Feature-detect `torch`, `navigator.share` and `navigator.canShare`; never assume them.
- No instance switching, API-token sign-in, certificate guidance, or backend changes.
- New user-facing strings go in `frontend/locales/en.json` only.
- Keep edits to shared files minimal.

## Review Focus

1. zxing runs 1D readers continuously, and a partial ITF read of a carton code is all digits. Bare digits are an Asset ID only from QR, DataMatrix and Code 128; EAN/UPC are products; every other symbology never navigates on digits.
2. Rendering a label outlasts the user gesture, so `navigator.share` throws `NotAllowedError`. The rendered file is kept and a second tap shares it.
3. The user dismisses the share sheet (`AbortError`): no fallback download, no error toast.
4. A camera without a torch, a camera switch, or a hidden page while the torch is on: the button hides or the state resets. `torchOn` is local state, never read from `getSettings()`.
5. The app is served under a base path (`__HOMEBOX_BASE__`): scanned URLs still resolve.

## Task 1: Scan classification

**Files:** create `frontend/lib/scan/classify.ts`, `frontend/lib/scan/classify.test.ts`.

**Produces:**

```ts
export type ScanTarget = { entityType: "item" | "location" | "asset" | "tag"; id: string };
export function parseAssetId(raw: string, format: string): string | null;
export function isProductFormat(format: string): boolean;          // "EAN_13" | "ean_13" | "EAN-13" ...
export function stripBase(pathname: string, base: string): string;
export function scanDestination(raw: string, format: string, base?: string): string | null; // route for the dialog
export function parseHomeboxTarget(raw: string, format: string, opts: { origin?: string; base?: string }): ScanTarget | null; // AR
```

`classify.ts` imports `parseScanResult` explicitly (no Nuxt auto-imports under vitest).

Rules:
- Formats are compared case-insensitively with `-`/`_` removed (`QR_CODE`, `qr_code`).
- `parseAssetId` (trimmed, non-zero, returned unchanged; the API strips dashes): bare `^\d{1,6}$` only for QR, DataMatrix, Code 128; dashed `^\d{3}-\d{3,}$` for those and Code 39; every other format → `null`.
- `stripBase`: removes the base only on a segment boundary, case-insensitively, whether or not the base has a trailing slash; base `/` or `""` changes nothing.
- `scanDestination`: product format → `null`. A bare path matching `^/(a|item|location|tag)/<id>` (base stripped) → that path. A URL (`parseScanResult`) → its pathname, base stripped, sanitised to `[a-zA-Z0-9-_/]` (existing behaviour, any origin); a pathname not starting with `/` → `null`. Else a plain Asset ID → `/assets/<id>`. Else `null`.
- `parseHomeboxTarget`: a bare path or same-origin URL matching the same four routes (case-insensitive) → target; a plain Asset ID → `{ entityType: "asset", id }`.

Tests: `000-042`, `42`, `000042` → `/assets/...` for `QR_CODE` and `DATA_MATRIX`; `ITF` + `123456` → `null`; `CODE_39` + `000-042` → `/assets/000-042`; `CODE_39` + `42` → `null`; `000-000`, `0`, `12345678`, `abc` → `null`; `96385074` with `EAN_8` → `null`; `https://h.example/tag/<uuid>` and `/tag/<uuid>` → tag in both functions; other origin → `null` for AR; base `/homebox/` stripped from `/HOMEBOX/A/000-042`; base `/home` leaves `/homestead` alone; base with and without trailing slash; uppercase `HTTPS://H.EXAMPLE/A/000-042`.

## Task 2: Scanner dialog

**Files:** modify `frontend/components/App/ScannerModal.vue`; create `frontend/lib/camera/torch.ts` + test.

**Produces:**

```ts
export function torchSupported(track: MediaStreamTrack | null | undefined): boolean; // getCapabilities?.().torch is true or an array containing true (spec changed to sequence<boolean>); both tested
export function setTorch(track: MediaStreamTrack, on: boolean): Promise<void>;       // applyConstraints({ advanced: [{ torch: on }] })
export function videoTrack(video: HTMLVideoElement | null | undefined): MediaStreamTrack | null;
```

- The decode callback: `scanDestination(text, BarcodeFormat[fmt], useAppBase())` → close and navigate. Otherwise product formats (now including `EAN_8`) fill `detectedBarcode`; anything else keeps the existing error. zxing's default reader (no hints) already reads DataMatrix and EAN-8, so no hints change.
- Torch: after `decodeFromVideoDevice` resolves, set `torchAvailable` from the video's track, unless the source changed or the dialog closed meanwhile. Reset `torchAvailable`/`torchOn` on source change and close. A failed `setTorch` hides the button.
- Layout below `sm`, every override prefixed `max-sm:` so desktop is unchanged: the dialog fills the screen (`max-sm:my-0 max-sm:min-h-dvh max-sm:max-w-full max-sm:content-start max-sm:p-4`), the video is `max-sm:h-[65dvh] max-sm:object-cover`. Torch button (`aria-pressed`) overlays the video's bottom right.
- Camera select and AR button become one control row: the select takes the remaining width, the AR button sits beside it (both full height, no stacking).

## Task 3: AR mode

**Files:** modify `frontend/workers/barcode-detector.ts`, `frontend/composables/use-barcode-detector.ts`, `frontend/components/Scanner/{ARControls,ARView,AROverlayCard}.vue`.

- Worker: `formats` = `["qr_code", "data_matrix"]` filtered by `BarcodeDetector.getSupportedFormats()`; if that rejects or filters to nothing, `["qr_code"]`.
- Composable: replace `parseHomeboxUrl` with `parseHomeboxTarget(raw, format, { origin, base })` (the worker's barcode `format`). `entityType` gains `"tag"`. `EntityData` gains `tag?: TagOut` and `totalItems?: number`; tag fetch is `api.tags.get(id)` + `api.items.getAll({ tags: [id] })`.
- Composable returns `torchAvailable`, `torchOn`, `toggleTorch()`. Capabilities are read after `video.play()` resolves (start and switch); reset in `teardown` and `switchCamera`. On return to a visible page, `torchOn` resets to false after `setTorch(track, false)`. A `toggleTorch` result is ignored if the session changed while pending.
- Card: tag branch (name, item count, first 3 names), tested before the `childItems` fallback; click goes to `/tag/<id>`.
- Controls: torch button only when `torchAvailable`.

## Task 4: Share helper

**Files:** create `frontend/lib/share.ts` + test.

```ts
export type ShareOutcome = "shared" | "cancelled" | "blocked" | "unsupported";
export function canShareFiles(files: File[], nav?: ShareNavigator): boolean; // share + canShare exist and canShare({files}) is true; a throw → false
export function shareFile(file: File, title: string, nav?: ShareNavigator): Promise<ShareOutcome>;
export function downloadBlob(blob: Blob, filename: string): void; // revokes the object URL on a timeout, not synchronously
```

`shareFile`: `AbortError` and `InvalidStateError` (a share sheet is already open) → `cancelled`; `NotAllowedError` → `blocked`; other errors or no support → `unsupported` (caller downloads). Tests cover each outcome with a fake navigator.

## Task 5: QR label in `PageQRCode.vue`

**Files:** modify `frontend/components/global/PageQRCode.vue`, `frontend/pages/item/[id]/index.vue` (pass `name`, `asset-id`), location and tag pages (pass `name`); create `frontend/lib/qr-label.ts` + test for `assetUrl(origin, base, assetId)` and `fileName(name)`.

- Optional props `name?: string`, `assetId?: string`. With an asset ID other than `000-000`, a two-option switch: "This page" / "Asset ID". Asset ID encodes `<origin><base>/a/<assetId>`, as server labels do.
- When the dialog is open, render the PNG ahead of the click: load the `/api/v1/qrcode` image, draw it on a canvas with the name and the asset ID or URL below, `toBlob("image/png")`. A stale render (mode or URL changed) is dropped. Download and Share are disabled until it is ready, so `share()` runs directly in the click.
- Buttons: Download PNG; Share QR label (falls back to download unless the outcome is `shared` or `cancelled`), disabled while a share is pending.

## Task 6: Share in `PrintDialog.vue`

**Files:** modify `frontend/components/LabelTemplate/PrintDialog.vue`.

- "Share" button beside Download, shown when `canShareFiles` accepts a probe PNG and PDF.
- Renders the same blob as Download. `shared` → close the dialog; `cancelled` → stay; `blocked` → keep the file, relabel the button "Share now", toast that the label is ready; `unsupported` → download.
- A render token is bumped when template, mode, ids or quantities change and when the dialog closes or reopens. It drops the kept file, and is checked after `await renderBlob`, before `share()`: a stale render is neither shared, kept nor downloaded.
- The button is disabled while rendering or sharing.

## Task 7: i18n and verification

`en.json`: `scanner.torch_on`, `scanner.torch_off`; `scanner_ar.tagged_items`; `components.global.page_qr_code.{download_png,share,asset_id,this_page,failed}`; `components.label_template.print_dialog.{share,share_now,share_ready}`.

Run in `frontend/`: `pnpm nuxi prepare`, then `pnpm vitest --run --config ./test/vitest.config.ts lib composables components --exclude 'lib/api/__test__/**'` (those need a running backend), `pnpm lint:ci`, `pnpm typecheck`.

## Notes from plan approval

- The scanner dialog also turns the torch off (state and device) when a hidden page becomes visible, as AR does.
- A failed or rejected `setTorch` hides the button in both places.
- `torch.ts` casts for the missing DOM torch types.
- `parseHomeboxTarget` without an `origin` rejects full URLs.
