# P-touch printing from the browser

Status: approved. Date: 2026-12-23. Revised 2026-12-24: the transport changed
from Bluetooth (Web Serial) to USB (WebUSB); see "Why not Bluetooth".

## Intent

Print Homebox labels on a Brother P-touch PT-D610BT from a MacBook, straight
from the browser, using [ptouch-rs](https://github.com/vowstar/ptouch-rs)
compiled to WebAssembly. The labels should look like three existing P-touch
Editor designs: an asset tag, a bin barcode and a bin QR label.

## Goals

- Connect to a PT-D610BT over a USB cable and print from the existing print
  dialog, for items and locations, with per-entity copy counts.
- Design these labels in the existing label template editor, on 12 mm and 24 mm
  tape, with a length that fits the content.
- Ship three starter templates matching the P-touch files.
- Report printer problems clearly: wrong tape, cover open, no tape, disconnect.

## Non-goals

- Importing `.lbx` files.
- Other printer models. Code that is model-specific is kept in one place, but
  only the PT-D610BT is supported and tested.
- Bluetooth, and iPhone, iPad, Firefox or Safari.
- Windows and Linux. Their own printer drivers usually hold the USB device;
  neither has been tried.
- Quick print (the one-click button stays server-side only), chain printing,
  precut and print quality options.
- New fonts. The renderer keeps using Go Regular and Go Bold.

## Anti-goals

- A label that prints but whose barcode or QR code does not scan.
- Silently reprinting, or reporting success the printer did not confirm.
- Changing how non-tape templates render.

## Constraints

- The transport is the WebUSB API, in Chrome or Edge, which needs HTTPS or
  `localhost`. The printer is USB `04f9:20e1`.
- Homebox sends `Permissions-Policy: usb=()`, which blocks WebUSB. It becomes
  `usb=(self)` in `backend/internal/web/mid/security.go`.
- ptouch-core is GPL-3.0-or-later. Homebox is AGPL-3.0, and GPL-3.0 section 13
  permits combining them. Vendored files keep their headers and license.

## Why not Bluetooth

The first build used Web Serial over Bluetooth, since Web Bluetooth only speaks
Low Energy and this printer uses classic Bluetooth. On the MacBook the serial
port carried data only once after each pairing: a later open succeeded but
macOS never reconnected, so the printer did not reply. A script reproduced this
without the browser. Chrome's own Bluetooth port failed to open. A WebUSB test
page then got 15 valid status replies out of 15, across page reloads.

## Approaches

**Who draws the label**

- **A (chosen):** Homebox templates render a PNG on the server; ptouch-rs in the
  browser turns it into printer commands. Reuses the editor, placeholders and
  print dialog. Needs auto-length added to the renderer.
- **B:** ptouch-render draws in the browser from `.lbx` files. Closer to P-touch
  Editor, but a second template system, a much larger WASM module and fonts to
  load in the browser.

**How ptouch-rs runs in a browser** (builder's call, made here)

ptouch-core's print sequence (`session.rs`) blocks while it waits for the
printer, and browser USB access is asynchronous.

- **Chosen:** reuse its pure code (command building, status parsing, tape table)
  and rewrite only the sequence as a Rust state machine that never waits. A thin
  TypeScript layer moves bytes and runs timers.
- Rejected: making `session.rs` asynchronous, a large patch that is hard to keep
  current. Blocking in a web worker, which needs cross-origin isolation headers
  that Homebox does not use.

## Design

### 1. Hardware test (first, throwaway)

A static page on `localhost` that opens the printer with WebUSB, sends
ptouch-rs's init and status request five times over, and shows the replies.
Pass: every reply starts `80 20 42 30 7c` and reports the loaded tape width.

### 2. WASM module: `ptouch-wasm/`

A new top-level Rust crate, next to `mcp-apps/`.

- `vendor/ptouch-core/`: copied from ptouch-rs commit
  `78d249566620e24142df18c50e99138713b8be1e`. Only the pure modules are copied;
  USB, network and the blocking session code are left out. The one addition
  exposes the PT-D610BT model profile. A `README` records the commit
  and changes.
- `src/`: `wasm-bindgen` wrapper with no I/O.
  - `raster(rgba, width, height, tapeDots)`: threshold at 50% luminance, then
    convert to raster lines (adapted from ptouch-render's `raster.rs`). The
    image height must equal the tape's dot count.
  - `PrintSession`: the state machine. It takes received bytes and timer
    expiries, and returns the next action: send these bytes, wait up to N ms,
    done, or failed with a reason.

The sequence follows the USB path of `session.rs` for this printer:

1. Discard stale input.
2. Send init, then a status request (10 s timeout). Check the model code is
   `0x7c` and no error is reported.
3. Check the loaded tape matches the template's tape.
4. Send the job from `protocol::build_print_job` (media width from the status,
   cut after each label), with automatic status notification switched on
   (`1B 69 21 00`). Without it the printer sends nothing over USB after a job:
   a capture on 2026-12-24 saw no packet in 60 s, and with it "printing
   completed" arrived after 4.5 s.
5. Read status packets until the printer reports printing completed. A phase
   change alone does not count. Give up after 10 minutes.

Each label sends init again, re-reads status and repeats steps 3 to 5. Without
the init the PT-D610BT prints the label after the first one blank; the status
check stops the batch if the cassette was swapped.

### 3. Browser transport and printing

- A composable in `frontend/composables/` owns the USB device. It reuses a
  previously permitted printer, and otherwise asks for one from the Print click
  (the browser requires a user gesture).
- The WASM module is loaded only when P-touch printing is used.
- For each entity it requests one PNG from the existing render endpoints, then
  prints it the requested number of times.
- One job at a time. The dialog shows "label 3 of 8" and a Cancel button, which
  stops before the next label.

### 4. Tape templates

- New presets, brand Brother, continuous: **TZe 12 mm** (10.8 mm printable,
  76 dots) and **TZe 24 mm** (18.1 mm printable, 128 dots), at 180 DPI. Add 180
  to the editor's DPI choices. Template height is the printable height; width is
  the label length.
- New per-template setting **Auto length**, on by default for tape presets,
  stored in the canvas JSON like the label border, so no database migration.
  - Output width is the rightmost content edge plus a margin equal to the
    leftmost element's offset. The template width is the minimum.
  - Text boxes do not wrap or clip on the right; only typed line breaks split
    lines. Barcodes and images keep their box size. Rotated text keeps its box.
  - PNG preview and PDF export use each rendered label's own width.
  - A length over the renderer's existing pixel limit is an error.
- Barcodes already scale by whole dots per module, which keeps them crisp. Tests
  pin this for the starter sizes.

### 5. Starter templates

Offered in the "create template" dialog. Positions follow the P-touch files.

| Starter | Tape | Content | Approximate length |
| --- | --- | --- | --- |
| Asset tag | 12 mm | QR of `item_url`; "Homebox" above bold `{{asset_id}}` | 34 mm |
| Bin barcode | 12 mm | Code 128 of `asset_id` with the number beneath | 75 mm |
| Bin QR | 24 mm | QR of `location_url`; large "Homebox" | 75 mm |

The QR codes use error correction M (15%), as in your files. With a 36-character
ID and a short domain they print at 2 dots per module (asset tag) and 3 (bin
QR). A much longer domain would make the code too big for the tape; the editor
already draws it shrunk and logs a warning, and printing does not change that.

A location with no asset ID prints the bin barcode label without a barcode.

### 6. Print dialog

A new destination, **P-touch (this browser)**, shown for tape templates. In a
browser without WebUSB it is disabled and says to use Chrome or Edge. It is
separate from the server-side label printer and the existing browser print,
which are unchanged. New text goes in `frontend/locales/en.json`.

### 7. Errors

| Situation | What happens |
| --- | --- |
| No printer chosen or permission refused | Stay in the dialog; nothing sent |
| Wrong tape width | Nothing sent; message names loaded and required widths |
| Printer error (cover, tape end, cutter) | Stop; show ptouch-rs's description |
| No confirmation or disconnect after sending | Stop; say the label may or may not have printed and to check before retrying |
| Unexpected model | Stop; say only the PT-D610BT is supported |

Nothing is retried automatically. A batch reports how many labels were confirmed.

### 8. Build

- Add a Rust stage to `Dockerfile`, `Dockerfile.hardened` and
  `Dockerfile.rootless`, and the toolchain to the frontend CI, release workflow,
  `Taskfile.yml`, `flake.nix` and the dev container.
- Built output goes to a git-ignored folder under `frontend/`. No binaries are
  committed. Frontend development then needs Rust installed.

### 9. Testing

- Rust: the job bytes match native ptouch-core for the same input; the state
  machine is tested with recorded and error status packets, split reads and
  timeouts.
- Go: tape preset heights, auto length, whole-dot barcode scaling, and that
  non-tape templates render the same as before.
- Frontend: lint and type check; the USB transport against a fake device.
- By you, on the printer: all three starters print, scan and look right; a wrong
  tape and an open cover report properly.

## Decided by you

- USB instead of Bluetooth, replacing it; printing from a MacBook.
- Approach A.
- Free fonts already in Homebox.

## My calls, worth checking

- "Homebox" stays literal text on the asset tag and bin QR, as in your files. Use
  `{{name}}` instead if it was standing in for the item or bin name.
- 12 mm uses ptouch-rs's 76-dot print height. Your files use 70 dots, so the
  starters keep content within the middle 70.
- Every label is cut, which uses more tape than chain printing.
- ptouch-core is vendored with a patch, not forked on GitHub.

## Left to the builder

Exact function and file names, the WASM build tool (`wasm-bindgen` CLI or
`wasm-pack`), and dialog layout details.
