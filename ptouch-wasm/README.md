# ptouch-wasm

Prints Homebox labels on a Brother PT-D610BT from the browser.

- `vendor/ptouch-core/`: the I/O-free parts of
  [ptouch-rs](https://github.com/vowstar/ptouch-rs); see its README.
- `src/raster.rs`: label image to raster lines.
- `src/job.rs`: the job format, one page per label.
- `src/session.rs`: the print sequence as a state machine. The browser side,
  `frontend/lib/ptouch/`, moves the bytes over WebUSB.

`./build.sh` writes the package the frontend imports to `frontend/lib/ptouch/pkg`
(not committed). Run it before building or type-checking the frontend. It needs
Rust through rustup. `cargo test` runs the tests.

GPL-3.0-or-later, like the code it derives from.
