# P-touch Web Printing Implementation Plan

> Revised 2026-12-24: the transport is now WebUSB, not Web Serial over Bluetooth.
> Where this plan and the spec differ, the spec is current.

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Print Homebox labels on a Brother PT-D610BT from desktop Chrome, using ptouch-rs compiled to WASM.

**Architecture:** The Go template renderer draws a 180 dpi PNG. A new `ptouch-wasm` crate turns it into raster lines and runs the print sequence as a state machine with no I/O. TypeScript moves bytes over Web Serial.

**Tech Stack:** Rust 1.100.1 + wasm-bindgen, Go, Nuxt 4 / Vue 3, vitest.

**Spec:** `docs/superpowers/specs/2026-12-23-ptouch-web-printing-design.md`

## Global Constraints

- ptouch-rs commit `78d249566620e24142df18c50e99138713b8be1e`; vendored files keep their SPDX headers.
- PT-D610BT only: status model code `0x7c`, 128-dot head, 180 dpi.
- TZe 12 mm = 76 dots (preset height 10.8 mm); TZe 24 mm = 128 dots (18.1 mm).
- Status request timeout 10 s; print silence limit 30 s; job limit 10 min.
- Nothing is retried automatically.
- Non-tape templates render exactly as before.
- No committed build output. User-facing text goes in `frontend/locales/en.json`.

## Review Focus

- Connection drops after the job is sent: report "may or may not have printed", and the next print reconnects (Task 4 test).
- Status packets split across reads, or stale notifications before the reply (Task 2 test).
- Dialog closed or Cancel pressed mid-batch: stop before the next label (Task 4 test).
- A very long name on an auto-length label: error, not a truncated or runaway label (Task 5 test).
- Center or right aligned text on an auto-length label stays inside the output (Task 5 test).

---

### Task 1: Hardware test

- [ ] Serve a throwaway page from the scratchpad; user runs it in Chrome. Pass: reply starts `80 20 42 30 7c`. On failure, stop and revisit the transport. Tasks 2 and 5 do not depend on the transport.

### Task 2: WASM crate

**Files:** `ptouch-wasm/{Cargo.toml,rust-toolchain.toml,build.sh,README.md}`, `ptouch-wasm/src/{lib.rs,raster.rs,session.rs}`, `ptouch-wasm/vendor/ptouch-core/`

**Produces:**
- `raster::raster_lines(rgba: &[u8], width: u32, height: u32, tape_dots: u16) -> Result<Vec<Vec<u8>>, String>`
- `session::Session` with `connect(now_ms)`, `print(lines, tape_mm, now_ms)`, `sent(now_ms)`, `data(bytes, now_ms)`, `timeout(now_ms)`, each returning `Action`
- `Action = Send(Vec<u8>) | Read { timeout_ms } | Connected { tape_mm } | Printed | Failed { kind, message }`; `kind` is `no_reply | unexpected_model | printer | wrong_tape | unconfirmed`
- JS: class `PtouchSession` (same methods, returning `{type, data?, timeoutMs?, tapeMm?, kind?, message?}`), `rasterLines(rgba, width, height, tapeDots)`
- `build.sh` writes to `frontend/lib/ptouch/pkg/`

- [ ] Vendor ptouch-core; gate `rusb`, `snmp2` and the blocking session behind default-on features `usb`, `network`; expose the PT-D610BT Bluetooth flags. Verify: `cargo test` in the vendored crate passes with default features, and `cargo build --target wasm32-unknown-unknown --no-default-features` succeeds.
- [ ] Failing tests: `raster_rejects_wrong_height`; `raster_centers_tape_in_head` (76-dot column, top and bottom pixel); `connect_sends_init_status_notify`; `status_split_across_reads`; `stale_notification_before_reply_is_ignored`; `wrong_model_fails`; `wrong_tape_sends_no_job`; `job_matches_ptouch_core` (bytes equal `protocol::build_print_job`); `printer_error_reports_description`; `silence_after_job_is_unconfirmed`; `total_job_deadline`.
- [ ] Implement, following `session.rs` (`init`, `read_bluetooth_status`, `receive_print_status_bounded`, `print_status_is_ready`). `cargo test` passes.
- [ ] `./build.sh` produces the JS package. Commit.

### Task 3: Permissions header

**Files:** `backend/internal/web/mid/security.go`, `security_test.go`

- [ ] Failing test `TestSecurityHeadersAllowSameOriginSerial`: header contains `serial=(self)` and `usb=()`. Change `serial=()`. `go test ./internal/web/mid/` passes. Commit.

### Task 4: Browser driver

**Files:** `frontend/lib/ptouch/{driver.ts,serial.ts,driver.test.ts}`, `frontend/composables/use-ptouch.ts`

**Consumes:** `PtouchSession`, `rasterLines`.

**Produces:**
- `serial.ts`: `openPort(): Promise<Link>`; `Link = { write(b), read(timeoutMs): Promise<Uint8Array|null>, close() }`. A timed-out read keeps its pending `reader.read()` for the next call.
- `driver.ts`: `drive(link, session, first: Action): Promise<Action>` (ends on Connected, Printed or Failed); `PtouchError { kind }`, adding kinds `disconnected | unsupported`.
- `use-ptouch.ts`: `{ supported, connect(), printLabels(pngs: Blob[] thunks, tapeMm, onProgress, signal) }`; loads WASM lazily; one job at a time.

- [ ] Failing tests with a fake link and fake session: `drive_sends_then_reads_until_done`; `read_timeout_calls_session_timeout`; `disconnect_after_send_is_unconfirmed`; `disconnect_before_send_is_disconnected`; `abort_stops_before_next_label`; `port_is_closed_after_failure`.
- [ ] Implement; `pnpm vitest --run lib/ptouch` passes. Commit.

### Task 5: Tape presets and auto length

**Files:** `backend/pkgs/labelmaker/{presets.go,template_renderer.go,auto_length.go,auto_length_test.go,pdf_renderer.go}`, `v1_ctrl_label_templates.go`

**Produces:** `LabelPreset.TapeMM int` (`json:"tapeMm,omitempty"`); keys `brother_tze_12mm`, `brother_tze_24mm`; canvas data key `autoLength: true`.

- [ ] Failing tests: `TestTapePresetHeights` (76 and 128 px at 180 dpi); `TestAutoLengthGrowsForLongText` (wider than template, ink not touching the right edge, one line); `TestAutoLengthKeepsMinimumWidth`; `TestAutoLengthCenteredTextStaysInside`; `TestAutoLengthOverLimitErrors`; `TestNoAutoLengthUnchanged`; `TestPDFUsesRenderedWidth`.
- [ ] Implement: width = max(template width, rightmost content edge + leftmost offset); text ignores wrap and autofit; rotated elements use their rotated box. `go test ./pkgs/labelmaker/ ./app/api/...` passes. Regenerate API types. Commit.

### Task 6: Editor and starters

**Files:** `frontend/components/LabelTemplate/{starters.json,auto-length.ts,CreateModal.vue,Editor/LabelSettings.vue}`, `pages/label-templates/[id]/edit.vue`, `locales/en.json`, `backend/pkgs/labelmaker/starters_test.go`

**Produces:** `starters.json`: `[{key: "asset_tag"|"bin_barcode"|"bin_qr", preset, width, height, dpi: 180, canvasData}]`.

- [ ] Failing Go test `TestStarterTemplatesRender`: loads `starters.json`; heights 76/76/128 px; QR modules are 2 and 3 dots; all ink on 12 mm starters lies in the middle 70 dots; each renders with sample item data.
- [ ] Write the starters; test passes.
- [ ] Editor: 180 DPI option, auto-length switch preserved across canvas saves, tape presets lock height instead of width. Create dialog: "Start from" choice. `pnpm lint && pnpm typecheck` passes. Commit.

### Task 7: Print dialog

**Files:** `frontend/components/LabelTemplate/PrintDialog.vue`, `locales/en.json`

- [ ] Add the "P-touch (this browser)" destination for tape templates; disabled with a reason without Web Serial; port requested inside the click; progress "label N of M", Cancel; messages per the spec's error table. Lint and typecheck pass. Commit.

### Task 8: Build and verify

**Files:** `Dockerfile`, `Dockerfile.hardened`, `Dockerfile.rootless`, `.github/workflows/{partial-frontend,binaries-publish,e2e-partial}.yaml`, `.gitlab-ci.yml`, `Taskfile.yml`, `flake.nix`, `.devcontainer/`, `.gitignore`, `.dockerignore`

- [ ] Add the WASM build before every frontend typecheck or build. Verify: clean `pnpm build`; `docker build` if Docker is available.
- [ ] Run the app, create each starter, and have the user print and scan all three, then try a wrong tape and an open cover.
- [ ] Review the whole diff. Commit.
