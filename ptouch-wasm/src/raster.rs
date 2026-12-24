// SPDX-License-Identifier: GPL-3.0-or-later
// SPDX-FileCopyrightText: 2026 Huang Rui <vowstar@gmail.com>
//
// Raster layout adapted from ptouch-rs, crates/ptouch-render/src/raster.rs.

//! RGBA image to printer raster lines.

/// Dots across the PT-D610BT print head.
pub const HEAD_DOTS: u16 = 128;

/// Convert an RGBA image whose height is the tape's printable dot count into
/// one raster line per column, centred on the print head. Pixels darker than
/// half luminance (composited on white) print.
pub fn raster_lines(
    rgba: &[u8],
    width: u32,
    height: u32,
    tape_dots: u16,
) -> Result<Vec<Vec<u8>>, String> {
    if height != u32::from(tape_dots) || height > u32::from(HEAD_DOTS) {
        return Err(format!(
            "The label is {height} dots high, but the tape prints {tape_dots}"
        ));
    }
    let (w, h) = (width as usize, height as usize);
    if w == 0 || Some(rgba.len()) != w.checked_mul(h).and_then(|n| n.checked_mul(4)) {
        return Err("The label image is empty or truncated".into());
    }

    let size = usize::from(HEAD_DOTS / 8);
    let offset = usize::from(HEAD_DOTS / 2) - h / 2;
    let dark = |x: usize, y: usize| {
        let p = &rgba[(y * w + x) * 4..][..4];
        let luma = (u32::from(p[0]) * 299 + u32::from(p[1]) * 587 + u32::from(p[2]) * 114) / 1000;
        let alpha = u32::from(p[3]);
        (luma * alpha + 255 * (255 - alpha)) / 255 < 128
    };

    Ok((0..w)
        .map(|x| {
            let mut line = vec![0u8; size];
            // Pin 0 is the bottom edge of the tape, so rows are read upwards.
            for i in 0..h {
                if dark(x, h - 1 - i) {
                    let pin = offset + i;
                    line[size - 1 - pin / 8] |= 1 << (pin % 8);
                }
            }
            line
        })
        .collect())
}
