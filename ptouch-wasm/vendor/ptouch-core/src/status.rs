// SPDX-License-Identifier: GPL-3.0-or-later
// SPDX-FileCopyrightText: 2026 Huang Rui <vowstar@gmail.com>
// SPDX-FileCopyrightText: Dominic Radermacher and the ptouch-print contributors
//
// Portions derived from ptouch-print, licensed GPL-3.0-or-later:
// https://git.familie-radermacher.ch/linux/ptouch-print.git

//! Printer status packet parsing for Brother P-Touch printers.
//!
//! The printer returns a 32-byte status packet. This module parses
//! that packet and provides human-readable descriptions for media type,
//! tape color, and text color fields.

use serde::{Deserialize, Serialize};

/// Size of the printer status packet in bytes.
pub const STATUS_PACKET_SIZE: usize = 32;

/// Parsed printer status from a 32-byte status packet.
///
/// The field names follow the Brother P-Touch status protocol. Their meanings
/// vary by model. The [PT-E550W, PT-P750W and PT-P710BT reference](https://download.brother.com/welcome/docp100064/cv_pte550wp750wp710bt_eng_raster_102.pdf#page=28)
/// reserves bytes 6, 7, 14, 30 and 31 and fixes bytes 12, 13, 16 and 23 at zero.
/// Bytes 26 through 29 have no documented bit assignments. Keep these bytes
/// for diagnostics. A zero does not establish battery charge, print density
/// or a hardware setting. The PT-D610BT has no verified mapping for these
/// fields, its power timers or Bluetooth preferences.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct PrinterStatus {
    /// Print head mark (byte 0).
    pub print_head_mark: u8,
    /// Size byte (byte 1).
    pub size: u8,
    /// Brother code (byte 2).
    pub brother_code: u8,
    /// Series code (byte 3).
    pub series_code: u8,
    /// Model code (byte 4).
    pub model_code: u8,
    /// Country code (byte 5).
    pub country_code: u8,
    /// Raw battery level field (byte 6).
    pub battery_level: u8,
    /// Raw extended error field (byte 7).
    pub extended_error: u8,
    /// Error info 1 (byte 8).
    pub error_info_1: u8,
    /// Error info 2 (byte 9).
    pub error_info_2: u8,
    /// Media width in millimeters (byte 10).
    pub media_width: u8,
    /// Media type (byte 11).
    pub media_type: u8,
    /// Number of colors (byte 12).
    pub num_colors: u8,
    /// Fonts (byte 13).
    pub fonts: u8,
    /// Raw Japanese fonts field (byte 14).
    pub japanese_fonts: u8,
    /// Mode (byte 15).
    pub mode: u8,
    /// Raw density field (byte 16).
    pub density: u8,
    /// Media length in millimeters (byte 17).
    pub media_length: u8,
    /// Status type (byte 18).
    pub status_type: u8,
    /// Phase type (byte 19).
    pub phase_type: u8,
    /// Phase number high byte (byte 20).
    pub phase_number_hi: u8,
    /// Phase number low byte (byte 21).
    pub phase_number_lo: u8,
    /// Notification number (byte 22).
    pub notification_number: u8,
    /// Expansion area (byte 23).
    pub expansion_area: u8,
    /// Tape color info (byte 24).
    pub tape_color: u8,
    /// Text color info (byte 25).
    pub text_color: u8,
    /// Raw hardware settings 1 field (byte 26).
    pub hw_settings_1: u8,
    /// Raw hardware settings 2 field (byte 27).
    pub hw_settings_2: u8,
    /// Raw hardware settings 3 field (byte 28).
    pub hw_settings_3: u8,
    /// Raw hardware settings 4 field (byte 29).
    pub hw_settings_4: u8,
    /// Raw hardware settings 5 field (byte 30).
    pub hw_settings_5: u8,
    /// Raw hardware settings 6 field (byte 31).
    pub hw_settings_6: u8,
}

impl PrinterStatus {
    /// Parse a 32-byte status packet into a PrinterStatus struct.
    ///
    /// Returns `None` if the buffer is too short.
    pub fn from_bytes(buf: &[u8]) -> Option<Self> {
        if buf.len() < STATUS_PACKET_SIZE {
            return None;
        }
        Some(PrinterStatus {
            print_head_mark: buf[0],
            size: buf[1],
            brother_code: buf[2],
            series_code: buf[3],
            model_code: buf[4],
            country_code: buf[5],
            battery_level: buf[6],
            extended_error: buf[7],
            error_info_1: buf[8],
            error_info_2: buf[9],
            media_width: buf[10],
            media_type: buf[11],
            num_colors: buf[12],
            fonts: buf[13],
            japanese_fonts: buf[14],
            mode: buf[15],
            density: buf[16],
            media_length: buf[17],
            status_type: buf[18],
            phase_type: buf[19],
            phase_number_hi: buf[20],
            phase_number_lo: buf[21],
            notification_number: buf[22],
            expansion_area: buf[23],
            tape_color: buf[24],
            text_color: buf[25],
            hw_settings_1: buf[26],
            hw_settings_2: buf[27],
            hw_settings_3: buf[28],
            hw_settings_4: buf[29],
            hw_settings_5: buf[30],
            hw_settings_6: buf[31],
        })
    }

    /// Serialize this status back into a 32-byte array.
    pub fn to_bytes(&self) -> [u8; STATUS_PACKET_SIZE] {
        [
            self.print_head_mark,
            self.size,
            self.brother_code,
            self.series_code,
            self.model_code,
            self.country_code,
            self.battery_level,
            self.extended_error,
            self.error_info_1,
            self.error_info_2,
            self.media_width,
            self.media_type,
            self.num_colors,
            self.fonts,
            self.japanese_fonts,
            self.mode,
            self.density,
            self.media_length,
            self.status_type,
            self.phase_type,
            self.phase_number_hi,
            self.phase_number_lo,
            self.notification_number,
            self.expansion_area,
            self.tape_color,
            self.text_color,
            self.hw_settings_1,
            self.hw_settings_2,
            self.hw_settings_3,
            self.hw_settings_4,
            self.hw_settings_5,
            self.hw_settings_6,
        ]
    }

    /// Returns true if any error bits are set.
    pub fn has_error(&self) -> bool {
        self.error_info_1 != 0 || self.error_info_2 != 0
    }

    fn uses_p710bt_status_table(&self) -> bool {
        matches!(self.model_code, 0x66 | 0x68 | 0x76)
    }

    /// Describe the error bits using the model's status table.
    ///
    /// On the models covered by the [`PrinterStatus`] raster reference,
    /// bit 5 of byte 9 means overheating. Unused bits retain their masks.
    pub fn error_description(&self) -> String {
        let mut errors = Vec::new();
        let p710 = self.uses_p710bt_status_table();
        let p900w = self.model_code == b'o';
        let first = [
            "No media",
            "End of media",
            "Cutter jam",
            "Weak battery",
            "Printer in use",
            "Printer turned off",
            "High-voltage adapter",
            "Fan motor error",
        ];
        let second = [
            "Replace media",
            "Expansion buffer full",
            "Communication error",
            "Communication buffer full",
            "Cover open",
            if p710 || p900w {
                "Overheating"
            } else {
                "Cancel key"
            },
            if p900w {
                "Black marking not detected"
            } else {
                "Media cannot be fed"
            },
            "System error",
        ];
        for (byte, value, labels, used) in [
            (8, self.error_info_1, first, 0x4d),
            (9, self.error_info_2, second, 0x31),
        ] {
            let known = if p710 {
                used
            } else if p900w && byte == 8 {
                0x4f // PT-P900W raster reference, error information 1
            } else {
                0xff
            };
            for (bit, label) in labels.iter().enumerate() {
                if value & known & (1 << bit) != 0 {
                    errors.push((*label).to_owned());
                }
            }
            let unknown = value & !known;
            if unknown != 0 {
                errors.push(format!(
                    "Unknown error bits in byte {byte} (0x{unknown:02x})"
                ));
            }
        }
        if errors.is_empty() {
            if self.status_type == 2 {
                "Printer reported an unspecified error".to_owned()
            } else {
                "No errors".to_owned()
            }
        } else {
            errors.join(", ")
        }
    }

    /// Combine the high and low phase bytes in wire order.
    pub fn phase_number(&self) -> u16 {
        u16::from_be_bytes([self.phase_number_hi, self.phase_number_lo])
    }

    /// Describe the phase type and number together. Zero can also indicate
    /// an unused phase field. Only a phase change can confirm receive readiness.
    pub fn phase_description(&self) -> &'static str {
        match (self.phase_type, self.phase_number()) {
            (0, 0) => "Waiting to receive",
            (0, 1) if self.uses_p710bt_status_table() => "Feeding",
            (1, 0) => "Printing",
            (1, 20) if self.uses_p710bt_status_table() => "Cover open while receiving",
            _ => "Unknown phase",
        }
    }

    /// Describe byte 22. The manual cutter notifications apply to the PT-E310BT.
    /// Check [`Self::status_type`] for a notification event (0x05).
    pub fn notification_name(&self) -> &'static str {
        match self.notification_number {
            0 => "None",
            1 if self.uses_p710bt_status_table() => "Cover open",
            2 if self.uses_p710bt_status_table() => "Cover closed",
            0x0b if self.model_code == 0x7d => "Waiting for manual cut",
            0x0c if self.model_code == 0x7d => "Manual cut finished",
            _ => "Unknown notification",
        }
    }

    /// Auto-cut bit in the echoed `ESC i M` command on the PT-E550W, PT-P750W
    /// and PT-P710BT. A zero mode can mean no command was sent. Other models
    /// return `None`.
    pub fn mode_auto_cut(&self) -> Option<bool> {
        self.uses_p710bt_status_table()
            .then_some(self.mode & 0x40 != 0)
    }

    /// Mirror bit in the same command echo as [`Self::mode_auto_cut`].
    pub fn mode_mirror(&self) -> Option<bool> {
        self.uses_p710bt_status_table()
            .then_some(self.mode & 0x80 != 0)
    }

    pub(crate) fn is_status_response(&self) -> bool {
        matches!(self.status_type, 0 | 2 | 4) || self.has_error()
    }

    pub(crate) fn has_usable_media(&self) -> bool {
        self.media_width > 0 && !matches!(self.media_type, 0 | 0xff) && self.error_info_1 & 1 == 0
    }

    /// Get the human-readable media type name.
    pub fn media_type_name(&self) -> &'static str {
        media_type_name(self.media_type)
    }

    /// Get the human-readable tape color name.
    pub fn tape_color_name(&self) -> &'static str {
        tape_color_name(self.tape_color)
    }

    /// Get the human-readable text color name.
    pub fn text_color_name(&self) -> &'static str {
        text_color_name(self.text_color)
    }

    /// Status type as defined by Brother's raster command protocol.
    pub fn status_type_name(&self) -> &'static str {
        match self.status_type {
            0x00 => "Reply to status request",
            0x01 => "Printing completed",
            0x02 => "Error occurred",
            0x03 => "IF mode finished",
            0x04 => "Power off",
            0x05 => "Notification",
            0x06 => "Phase change",
            _ => "Unknown",
        }
    }

    /// The printer has fed the tape and waits for it to be cut (notification
    /// 0x0B, PT-E310BT manual cutter).
    pub fn is_cut_wait_started(&self) -> bool {
        self.status_type == 0x05 && self.notification_number == 0x0B
    }

    /// The tape was cut and the printer carries on (notification 0x0C).
    pub fn is_cut_wait_finished(&self) -> bool {
        self.status_type == 0x05 && self.notification_number == 0x0C
    }

    /// Whether a phase change confirms the printer can receive the next page.
    pub fn is_waiting_to_receive(&self) -> bool {
        self.status_type == 0x06 && self.phase_type == 0 && self.phase_number() == 0
    }
}

/// Get the human-readable media type name for a media type byte.
pub fn media_type_name(media_type: u8) -> &'static str {
    match media_type {
        0x00 => "No media",
        0x01 => "Laminated tape",
        0x03 => "Non-laminated tape",
        0x04 => "Fabric tape",
        0x11 => "Heat-shrink tube (2:1)",
        0x13 => "Flexi tape",
        0x14 => "Flexible ID tape",
        0x15 => "Satin tape",
        0x17 => "Heat-shrink tube (3:1)",
        0xFF => "Incompatible tape",
        _ => "Unknown media type",
    }
}

/// Get the human-readable tape color name for a tape color byte.
pub fn tape_color_name(tape_color: u8) -> &'static str {
    match tape_color {
        0x01 => "White",
        0x02 => "Other",
        0x03 => "Clear",
        0x04 => "Red",
        0x05 => "Blue",
        0x06 => "Yellow",
        0x07 => "Green",
        0x08 => "Black",
        0x09 => "Clear (white text)",
        0x20 => "Matte white",
        0x21 => "Matte clear",
        0x22 => "Matte silver",
        0x23 => "Satin gold",
        0x24 => "Satin silver",
        0x30 => "Blue (D)",
        0x31 => "Red (D)",
        0x40 => "Fluorescent orange",
        0x41 => "Fluorescent yellow",
        0x50 => "Berry pink (S)",
        0x51 => "Light gray (S)",
        0x52 => "Lime green (S)",
        0x60 => "Yellow (F)",
        0x61 => "Pink (F)",
        0x62 => "Blue (F)",
        0x70 => "White (heat-shrink tube)",
        0x71 => "White (heat-shrink tube 2)",
        0x90 => "White (flex. ID)",
        0x91 => "Yellow (flex. ID)",
        0xF0 => "Cleaning",
        0xF1 => "Stencil",
        0xFF => "Incompatible",
        _ => "Unknown tape color",
    }
}

/// Get the human-readable text color name for a text color byte.
pub fn text_color_name(text_color: u8) -> &'static str {
    match text_color {
        0x01 => "White",
        0x02 => "Other",
        0x04 => "Red",
        0x05 => "Blue",
        0x08 => "Black",
        0x0A => "Gold",
        0x62 => "Blue (F)",
        0xF0 => "Cleaning",
        0xF1 => "Stencil",
        0xFF => "Incompatible",
        _ => "Unknown text color",
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn documented_error_masks_and_mode_echo_are_model_specific() {
        let mut status = PrinterStatus::from_bytes(&[0; 32]).unwrap();
        status.error_info_1 = 0xff;
        status.error_info_2 = 0xff;
        for model in [0x66, 0x68, 0x76] {
            status.model_code = model;
            assert_eq!(
                status.error_description(),
                "No media, Cutter jam, Weak battery, High-voltage adapter, Unknown error bits in byte 8 (0xb2), Replace media, Cover open, Overheating, Unknown error bits in byte 9 (0xce)"
            );
            for (mode, cut, mirror) in [
                (0, false, false),
                (0x40, true, false),
                (0x80, false, true),
                (0xc1, true, true),
            ] {
                status.mode = mode;
                assert_eq!(status.mode_auto_cut(), Some(cut));
                assert_eq!(status.mode_mirror(), Some(mirror));
                assert_eq!(status.to_bytes()[15], mode);
            }
        }
        status.model_code = 0x7c;
        assert_eq!(status.mode_auto_cut(), None);
        assert_eq!(status.mode_mirror(), None);
        assert!(status.error_description().contains("Cancel key"));
        assert!(status.error_description().contains("End of media"));
        status.error_info_1 = 0;
        status.error_info_2 = 0;
        assert_eq!(status.error_description(), "No errors");
    }

    #[test]
    fn phases_notifications_and_unknown_codes_keep_the_wire_values() {
        let mut status = PrinterStatus::from_bytes(&[0; 32]).unwrap();
        status.model_code = 0x76;
        for (phase, number, description) in [
            (0, 0_u16, "Waiting to receive"),
            (0, 1, "Feeding"),
            (1, 0, "Printing"),
            (1, 20, "Cover open while receiving"),
            (1, 0x0114, "Unknown phase"),
            (0xfe, 0, "Unknown phase"),
        ] {
            status.phase_type = phase;
            [status.phase_number_hi, status.phase_number_lo] = number.to_be_bytes();
            assert_eq!(status.phase_number(), number);
            assert_eq!(status.phase_description(), description);
        }
        for (model, code, name) in [
            (0x76, 0, "None"),
            (0x76, 1, "Cover open"),
            (0x76, 2, "Cover closed"),
            (0x7d, 11, "Waiting for manual cut"),
            (0x7d, 12, "Manual cut finished"),
            (0x76, 11, "Unknown notification"),
            (0x7c, 0xfe, "Unknown notification"),
        ] {
            status.model_code = model;
            status.notification_number = code;
            assert_eq!(status.notification_name(), name);
            assert_eq!(status.to_bytes()[22], code);
        }
        status.tape_color = 0x0b;
        assert_eq!(status.tape_color_name(), "Unknown tape color");
        assert_eq!(status.to_bytes()[24], 0x0b);
    }

    #[test]
    fn test_parse_status() {
        let mut buf = [0u8; 32];
        buf[10] = 24; // media width = 24mm
        buf[11] = 0x01; // laminated tape
        buf[24] = 0x01; // white tape
        buf[25] = 0x08; // black text

        let status = PrinterStatus::from_bytes(&buf).unwrap();
        assert_eq!(status.media_width, 24);
        assert_eq!(status.media_type_name(), "Laminated tape");
        assert_eq!(status.tape_color_name(), "White");
        assert_eq!(status.text_color_name(), "Black");
        assert!(!status.has_error());
    }

    #[test]
    fn test_short_buffer() {
        let buf = [0u8; 16];
        assert!(PrinterStatus::from_bytes(&buf).is_none());
    }

    #[test]
    fn test_error_detection() {
        let mut buf = [0u8; 32];
        buf[8] = 0x01; // No media error
        let status = PrinterStatus::from_bytes(&buf).unwrap();
        assert!(status.has_error());
        assert!(status.error_description().contains("No media"));
    }

    #[test]
    fn test_roundtrip() {
        let mut buf = [0u8; 32];
        for (i, b) in buf.iter_mut().enumerate() {
            *b = i as u8;
        }
        let status = PrinterStatus::from_bytes(&buf).unwrap();
        assert_eq!(status.to_bytes(), buf);
    }

    #[test]
    fn test_phase_change_status_and_waiting_to_receive() {
        let mut buf = [0u8; 32];
        buf[18] = 0x06;
        let status = PrinterStatus::from_bytes(&buf).unwrap();

        assert_eq!(status.status_type_name(), "Phase change");
        assert!(status.is_waiting_to_receive());
    }

    #[test]
    fn test_status_type_names_match_protocol() {
        let expected = [
            (0x00, "Reply to status request"),
            (0x01, "Printing completed"),
            (0x02, "Error occurred"),
            (0x03, "IF mode finished"),
            (0x04, "Power off"),
            (0x05, "Notification"),
            (0x06, "Phase change"),
            (0x07, "Unknown"),
        ];

        for (status_type, name) in expected {
            let mut buf = [0u8; 32];
            buf[18] = status_type;
            let status = PrinterStatus::from_bytes(&buf).unwrap();
            assert_eq!(status.status_type_name(), name);
        }
    }

    #[test]
    fn test_printing_phase_is_not_waiting_to_receive() {
        let mut buf = [0u8; 32];
        buf[18] = 0x06;
        buf[19] = 0x01;
        let status = PrinterStatus::from_bytes(&buf).unwrap();

        assert!(!status.is_waiting_to_receive());
    }
}
