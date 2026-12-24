# ptouch-core (trimmed)

Copied from <https://github.com/vowstar/ptouch-rs>, crate `crates/ptouch-core`,
commit `78d249566620e24142df18c50e99138713b8be1e`. GPL-3.0-or-later (`LICENSE`,
`NOTICE`).

Only the code that does no I/O is kept, so that it builds for
`wasm32-unknown-unknown`. Changes from upstream:

- Removed USB, Bluetooth, network, diagnostics, cancellation and the blocking
  print session.
- `lib.rs` declares only the remaining modules and exports
  `pt_d610bt_bluetooth_flags`.
- `error.rs` has no USB variants.
- `model.rs` allows dead code.

The print sequence lives in `../../src/session.rs`, ported from upstream's
`session.rs`.
