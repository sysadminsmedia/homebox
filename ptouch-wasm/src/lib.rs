// SPDX-License-Identifier: GPL-3.0-or-later
//! PT-D610BT printing for the browser: rasterising and the print sequence.
//! Nothing here does I/O; see `session` for how the host drives it.

#[cfg(target_arch = "wasm32")]
mod bindings;
mod job;
pub mod raster;
pub mod session;
