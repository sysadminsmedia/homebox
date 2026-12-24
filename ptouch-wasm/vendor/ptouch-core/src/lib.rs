// SPDX-License-Identifier: GPL-3.0-or-later
// SPDX-FileCopyrightText: 2026 Huang Rui <vowstar@gmail.com>

//! The I/O-free parts of ptouch-rs's printer protocol library. See README.md.

mod model;

pub mod device;
pub mod error;
pub mod protocol;
pub mod status;
pub mod tape;

pub use device::{DeviceFlags, DeviceInfo, PrinterInfo};
pub use error::{PtouchError, Result};
pub use protocol::PrintQuality;
pub use status::PrinterStatus;
pub use tape::TapeInfo;

/// Flags upstream uses for a PT-D610BT reached over Bluetooth.
pub fn pt_d610bt_bluetooth_flags() -> DeviceFlags {
    device::PT_D610BT.flags | DeviceFlags::AUTO_STATUS_NOTIFICATION
}
