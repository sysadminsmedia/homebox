// SPDX-License-Identifier: GPL-3.0-or-later
use ptouch_core::status::{PrinterStatus, STATUS_PACKET_SIZE};
use ptouch_wasm::raster::raster_lines;
use ptouch_wasm::session::{Action, FailKind, Session};

fn white(width: u32, height: u32) -> Vec<u8> {
    vec![255; (width * height * 4) as usize]
}

fn black_pixel(img: &mut [u8], width: u32, x: u32, y: u32) {
    let i = ((y * width + x) * 4) as usize;
    img[i..i + 3].fill(0);
}

/// A 32-byte PT-D610BT status packet.
fn packet(status_type: u8, phase_type: u8, media_width: u8) -> [u8; STATUS_PACKET_SIZE] {
    let mut p = [0u8; STATUS_PACKET_SIZE];
    p[..5].copy_from_slice(&[0x80, 0x20, 0x42, 0x30, 0x7c]);
    p[10] = media_width;
    p[11] = 0x01;
    p[18] = status_type;
    p[19] = phase_type;
    p
}

fn reply() -> [u8; STATUS_PACKET_SIZE] {
    packet(0x00, 0, 12)
}

/// The printer's "printing completed" report.
fn done() -> [u8; STATUS_PACKET_SIZE] {
    packet(0x01, 0, 12)
}

/// A phase change saying the printer can take the next page.
fn ready() -> [u8; STATUS_PACKET_SIZE] {
    let p = packet(0x06, 0, 12);
    assert!(
        PrinterStatus::from_bytes(&p)
            .unwrap()
            .is_waiting_to_receive()
    );
    p
}

fn failed(action: Action) -> (FailKind, String) {
    match action {
        Action::Failed { kind, message } => (kind, message),
        other => panic!("expected failure, got {other:?}"),
    }
}

/// Run connect up to the point where the status reply is awaited.
fn awaiting_status() -> Session {
    let mut s = Session::new();
    assert!(matches!(s.connect(0.0), Action::Read { .. })); // drain
    assert_eq!(
        s.timeout(100.0),
        Action::Send(ptouch_core::protocol::cmd_init())
    );
    assert_eq!(
        s.sent(100.0),
        Action::Send(ptouch_core::protocol::cmd_status_request())
    );
    assert_eq!(s.sent(100.0), Action::Read { timeout_ms: 10_000 });
    s
}

fn connected() -> Session {
    let mut s = awaiting_status();
    assert_eq!(s.data(&reply(), 200.0), Action::Connected { tape_mm: 12 });
    s
}

/// Start a print and answer its status query, returning the first job action.
fn start_print(s: &mut Session) -> Action {
    let mut img = white(3, 76);
    black_pixel(&mut img, 3, 1, 0);
    s.print(&img, 3, 76, 12, 1_000.0);
    s.sent(1_000.0); // reset
    s.sent(1_000.0); // status request
    s.data(&reply(), 1_000.0)
}

/// Accept every job chunk; returns the chunks and the action after the last.
fn send_job(s: &mut Session, mut action: Action) -> (Vec<Vec<u8>>, Action) {
    let mut chunks = Vec::new();
    while let Action::Send(data) = action {
        chunks.push(data);
        action = s.sent(2_000.0);
    }
    (chunks, action)
}

#[test]
fn raster_rejects_wrong_height() {
    assert!(raster_lines(&white(4, 70), 4, 70, 76).is_err());
    assert!(raster_lines(&white(4, 76)[1..], 4, 76, 76).is_err());
    assert!(raster_lines(&[], 0, 76, 76).is_err());
}

#[test]
fn raster_centers_tape_in_head() {
    let mut img = white(2, 76);
    black_pixel(&mut img, 2, 0, 0); // top
    black_pixel(&mut img, 2, 1, 75); // bottom
    let lines = raster_lines(&img, 2, 76, 76).unwrap();
    // 76 dots centred on 128 occupy head pins 26..=101, pin 0 being the bottom.
    let mut top = vec![0u8; 16];
    top[15 - 101 / 8] = 1 << (101 % 8);
    let mut bottom = vec![0u8; 16];
    bottom[15 - 26 / 8] = 1 << (26 % 8);
    assert_eq!(lines, vec![top, bottom]);
}

#[test]
fn connect_sends_init_then_status() {
    connected();
}

#[test]
fn status_split_across_reads() {
    let mut s = awaiting_status();
    assert!(matches!(s.data(&reply()[..7], 150.0), Action::Read { .. }));
    assert!(matches!(
        s.data(&reply()[7..], 160.0),
        Action::Connected { .. }
    ));
}

#[test]
fn stale_notification_before_reply_is_ignored() {
    let mut s = awaiting_status();
    assert!(matches!(s.data(&ready(), 150.0), Action::Read { .. }));
    assert!(matches!(s.data(&reply(), 160.0), Action::Connected { .. }));
}

#[test]
fn no_reply_fails() {
    let mut s = awaiting_status();
    assert_eq!(failed(s.timeout(10_200.0)).0, FailKind::NoReply);
}

#[test]
fn wrong_model_fails() {
    let mut s = awaiting_status();
    let mut p = reply();
    p[4] = 0x76;
    assert_eq!(failed(s.data(&p, 200.0)).0, FailKind::UnexpectedModel);
}

#[test]
fn wrong_tape_sends_no_job() {
    let mut s = connected();
    s.print(&white(3, 128), 3, 128, 24, 1_000.0);
    s.sent(1_000.0);
    s.sent(1_000.0);
    let (kind, message) = failed(s.data(&reply(), 1_000.0));
    assert_eq!(kind, FailKind::WrongTape);
    assert!(
        message.contains("12") && message.contains("24"),
        "{message}"
    );
    assert!(!s.job_started());
}

#[test]
fn job_matches_ptouch_core() {
    let mut s = connected();
    let first = start_print(&mut s);
    assert!(s.job_started());
    let (chunks, after) = send_job(&mut s, first);
    let mut img = white(3, 76);
    black_pixel(&mut img, 3, 1, 0);
    let expected = ptouch_core::protocol::build_print_job(
        &raster_lines(&img, 3, 76, 76).unwrap(),
        ptouch_core::pt_d610bt_flags(),
        &ptouch_core::protocol::JobOptions {
            media_width: 12,
            ..Default::default()
        },
    );
    // Plus the command that turns on the printer's reports, which the
    // PT-D610BT does not send over USB without it.
    let mut expected = expected;
    expected.insert(1, vec![0x1b, 0x69, 0x21, 0x00]);
    assert_eq!(chunks, expected);
    // No shorter silence limit than the whole job's, which started at 1 s.
    assert_eq!(
        after,
        Action::Read {
            timeout_ms: 599_000
        }
    );
    assert_eq!(s.data(&done(), 3_000.0), Action::Printed);
}

#[test]
fn only_a_completion_report_confirms_the_label() {
    let mut s = connected();
    let first = start_print(&mut s);
    send_job(&mut s, first);
    // ready() would satisfy the Bluetooth handshake; over USB it can arrive
    // between internal buffers, before the label has printed.
    assert!(matches!(s.data(&ready(), 3_000.0), Action::Read { .. }));
    assert!(matches!(s.data(&[], 3_100.0), Action::Read { .. }));
    assert_eq!(s.data(&done(), 3_200.0), Action::Printed);
}

#[test]
fn printer_error_reports_description() {
    let mut s = connected();
    let first = start_print(&mut s);
    send_job(&mut s, first);
    let mut p = packet(0x02, 0, 12);
    p[9] = 0x10; // cover open
    let (kind, message) = failed(s.data(&p, 3_000.0));
    assert_eq!(kind, FailKind::Printer);
    assert_eq!(
        message,
        PrinterStatus::from_bytes(&p).unwrap().error_description()
    );
}

#[test]
fn silence_after_job_is_unconfirmed() {
    let mut s = connected();
    let first = start_print(&mut s);
    send_job(&mut s, first);
    assert_eq!(failed(s.timeout(601_100.0)).0, FailKind::Unconfirmed);
}

#[test]
fn total_job_deadline() {
    let mut s = connected();
    let first = start_print(&mut s);
    send_job(&mut s, first);
    let printing = packet(0x06, 1, 12);
    let mut now = 2_000.0;
    while now + 20_000.0 < 600_000.0 {
        now += 20_000.0;
        assert!(
            matches!(s.data(&printing, now), Action::Read { .. }),
            "at {now}"
        );
    }
    assert_eq!(
        failed(s.data(&printing, 601_500.0)).0,
        FailKind::Unconfirmed
    );
}

/// The PT-D610BT prints a blank label for a job that follows another without a
/// reset in between.
#[test]
fn every_label_resets_and_rechecks_the_printer() {
    let mut s = connected();
    let first = start_print(&mut s);
    send_job(&mut s, first);
    s.data(&done(), 3_000.0);
    assert_eq!(
        s.print(&white(3, 76), 3, 76, 12, 4_000.0),
        Action::Send(ptouch_core::protocol::cmd_init())
    );
    assert_eq!(
        s.sent(4_000.0),
        Action::Send(ptouch_core::protocol::cmd_status_request())
    );
    assert!(!s.job_started());
}
