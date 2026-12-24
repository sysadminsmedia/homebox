// SPDX-License-Identifier: GPL-3.0-or-later
// SPDX-FileCopyrightText: 2026 Huang Rui <vowstar@gmail.com>
// SPDX-FileCopyrightText: Dominic Radermacher and the ptouch-print contributors
//
// Ported from ptouch-rs, crates/ptouch-core/src/session.rs (the USB paths of
// `init`, `get_status` and `receive_print_completion`), as a state machine for
// a host that cannot block.

//! The PT-D610BT USB print sequence with no I/O.
//!
//! A batch of labels is one printer job: a page per label, after an empty one
//! (see `job`). The job stays open until a label is printed as the last one, or
//! [`Session::finish`] closes it.
//!
//! The host calls [`Session::connect`], [`Session::print`] or
//! [`Session::finish`], then carries out
//! the returned [`Action`] and reports back: [`Session::sent`] after a `Send`,
//! [`Session::data`] or [`Session::timeout`] after a `Read`. `now` is any
//! monotonic clock in milliseconds.

use std::collections::VecDeque;

use ptouch_core::protocol;
use ptouch_core::status::{PrinterStatus, STATUS_PACKET_SIZE};

use crate::job::{self, Position};
use crate::raster::raster_lines;

const DRAIN_TIMEOUT_MS: u32 = 100;
const DRAIN_LIMIT: usize = 4096;
const STATUS_TIMEOUT_MS: f64 = 10_000.0;
const JOB_TIMEOUT_MS: f64 = 600_000.0;
const MODEL_CODE: u8 = 0x7c;

#[derive(Debug, Clone, Copy, PartialEq, Eq, serde::Serialize)]
#[serde(rename_all = "snake_case")]
pub enum FailKind {
    NoReply,
    UnexpectedModel,
    Printer,
    WrongTape,
    Unconfirmed,
}

#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize)]
#[serde(
    tag = "type",
    rename_all = "snake_case",
    rename_all_fields = "camelCase"
)]
pub enum Action {
    Send(#[serde(skip)] Vec<u8>),
    Read { timeout_ms: u32 },
    Connected { tape_mm: u8 },
    Printed,
    Failed { kind: FailKind, message: String },
}

/// A label that has not been sent yet.
struct Label {
    lines: Vec<Vec<u8>>,
    tape_mm: u8,
    last: bool,
}

/// What the page being printed is.
#[derive(Debug, Clone, Copy)]
enum Page {
    /// The empty page that opens a job.
    Lead,
    Label {
        last: bool,
    },
    /// An empty page that closes a job early.
    Closing,
}

enum Phase {
    Idle,
    Drain {
        seen: usize,
    },
    SendInit,
    SendStatus,
    AwaitStatus {
        deadline: f64,
        reply: Option<PrinterStatus>,
    },
    SendPage {
        rest: VecDeque<Vec<u8>>,
        page: Page,
        started: f64,
    },
    AwaitPage {
        page: Page,
        started: f64,
        completed: bool,
    },
}

pub struct Session {
    phase: Phase,
    frames: Vec<u8>,
    /// The label waiting to be sent; `None` while connecting.
    label: Option<Label>,
    /// The tape width of the job the printer is in the middle of.
    open: Option<u8>,
    job_started: bool,
}

impl Default for Session {
    fn default() -> Self {
        Self::new()
    }
}

impl Session {
    pub fn new() -> Self {
        Self {
            phase: Phase::Idle,
            frames: Vec::new(),
            label: None,
            open: None,
            job_started: false,
        }
    }

    /// Whether print data for the current label may have reached the printer.
    pub fn job_started(&self) -> bool {
        self.job_started
    }

    /// Reset the printer and check what it is.
    pub fn connect(&mut self, _now: f64) -> Action {
        self.label = None;
        self.open = None;
        self.job_started = false;
        self.frames.clear();
        self.phase = Phase::Drain { seen: 0 };
        Action::Read {
            timeout_ms: DRAIN_TIMEOUT_MS,
        }
    }

    /// Print one label on a connected printer. `rgba` is the label image;
    /// `last` ends the job after it.
    pub fn print(
        &mut self,
        rgba: &[u8],
        width: u32,
        height: u32,
        tape_mm: u8,
        last: bool,
        now: f64,
    ) -> Action {
        self.job_started = false;
        self.frames.clear();
        let Some(tape) = ptouch_core::tape::find_tape(tape_mm, 180) else {
            return self.fail(
                FailKind::WrongTape,
                format!("Unsupported tape: {tape_mm} mm"),
            );
        };
        let lines = match raster_lines(rgba, width, height, tape.pixels) {
            Ok(lines) => lines,
            Err(message) => return self.fail(FailKind::WrongTape, message),
        };
        self.label = Some(Label {
            lines,
            tape_mm,
            last,
        });
        match self.open {
            // Mid-job: the next page follows directly, with no reset.
            Some(open) if open == tape_mm => self.send_label(now),
            Some(open) => self.fail(
                FailKind::WrongTape,
                format!("The job was started on {open} mm tape"),
            ),
            // A reset before every job: without one the PT-D610BT can print
            // the job blank.
            None => {
                self.phase = Phase::SendInit;
                Action::Send(protocol::cmd_init())
            }
        }
    }

    /// Close a job that was left open, pushing out the last label. Reports
    /// printed at once if there is none.
    pub fn finish(&mut self, now: f64) -> Action {
        let Some(tape_mm) = self.open else {
            return Action::Printed;
        };
        self.label = None;
        self.frames.clear();
        let chunks = job::empty_page(tape_mm, Position::Last);
        self.send_page(chunks, Page::Closing, now, now)
    }

    pub fn sent(&mut self, now: f64) -> Action {
        match std::mem::replace(&mut self.phase, Phase::Idle) {
            Phase::SendInit => self.request_status(),
            Phase::SendStatus => {
                self.phase = Phase::AwaitStatus {
                    deadline: now + STATUS_TIMEOUT_MS,
                    reply: None,
                };
                read(STATUS_TIMEOUT_MS)
            }
            Phase::SendPage {
                rest,
                page,
                started,
            } => self.send_next(rest, page, started, now),
            _ => self.fail(FailKind::Printer, "Nothing was being sent".into()),
        }
    }

    pub fn data(&mut self, bytes: &[u8], now: f64) -> Action {
        match std::mem::replace(&mut self.phase, Phase::Idle) {
            Phase::Drain { seen } => {
                let seen = seen + bytes.len();
                if seen >= DRAIN_LIMIT {
                    return self.fail(
                        FailKind::Printer,
                        "The printer is still sending data".into(),
                    );
                }
                self.phase = Phase::Drain { seen };
                Action::Read {
                    timeout_ms: DRAIN_TIMEOUT_MS,
                }
            }
            Phase::AwaitStatus { deadline, reply } => self.status_data(bytes, deadline, reply, now),
            Phase::AwaitPage {
                page,
                started,
                completed,
            } => {
                self.frames.extend_from_slice(bytes);
                self.completion(page, started, completed, now)
            }
            _ => self.fail(FailKind::Printer, "No data was expected".into()),
        }
    }

    pub fn timeout(&mut self, now: f64) -> Action {
        match std::mem::replace(&mut self.phase, Phase::Idle) {
            Phase::Drain { .. } => {
                self.phase = Phase::SendInit;
                Action::Send(protocol::cmd_init())
            }
            Phase::AwaitStatus {
                reply: Some(status),
                ..
            } => self.accept(status, now),
            Phase::AwaitStatus { .. } => self.no_reply(),
            Phase::AwaitPage { .. } => self.unconfirmed(),
            _ => self.fail(FailKind::Printer, "No reply was expected".into()),
        }
    }

    fn fail(&mut self, kind: FailKind, message: String) -> Action {
        self.phase = Phase::Idle;
        self.open = None;
        Action::Failed { kind, message }
    }

    fn no_reply(&mut self) -> Action {
        self.fail(FailKind::NoReply, "The printer did not reply".into())
    }

    fn unconfirmed(&mut self) -> Action {
        self.fail(
            FailKind::Unconfirmed,
            "The printer did not confirm that the label printed".into(),
        )
    }

    fn request_status(&mut self) -> Action {
        self.phase = Phase::SendStatus;
        Action::Send(protocol::cmd_status_request())
    }

    fn pop_status(&mut self) -> Option<Result<PrinterStatus, Action>> {
        if self.frames.len() < STATUS_PACKET_SIZE {
            return None;
        }
        let packet: Vec<u8> = self.frames.drain(..STATUS_PACKET_SIZE).collect();
        let status = match PrinterStatus::from_bytes(&packet) {
            Some(s) if s.print_head_mark == 0x80 && s.size == 0x20 => s,
            _ => {
                return Some(Err(self.fail(
                    FailKind::Printer,
                    "The printer sent an invalid status".into(),
                )));
            }
        };
        if status.brother_code != 0x42
            || status.series_code != 0x30
            || status.model_code != MODEL_CODE
        {
            return Some(Err(self.fail(
                FailKind::UnexpectedModel,
                "Only the PT-D610BT is supported".into(),
            )));
        }
        Some(Ok(status))
    }

    /// Fail on an error or power-off report.
    fn check_error(&mut self, status: &PrinterStatus) -> Result<(), Action> {
        if status.has_error() || status.status_type == 0x02 {
            return Err(self.fail(FailKind::Printer, status.error_description()));
        }
        if status.status_type == 0x04 {
            return Err(self.fail(FailKind::Printer, "Printer turned off".into()));
        }
        Ok(())
    }

    fn status_data(
        &mut self,
        bytes: &[u8],
        deadline: f64,
        mut reply: Option<PrinterStatus>,
        now: f64,
    ) -> Action {
        self.frames.extend_from_slice(bytes);
        while let Some(popped) = self.pop_status() {
            let status = match popped {
                Ok(status) => status,
                Err(failed) => return failed,
            };
            if status.has_error() || matches!(status.status_type, 0x02 | 0x04) {
                return self.accept(status, now);
            }
            // Notifications left over from an earlier page are not the reply.
            if status.status_type == 0x00 {
                reply = Some(status);
            }
        }
        if self.frames.is_empty()
            && let Some(status) = reply.take()
        {
            return self.accept(status, now);
        }
        if now >= deadline {
            return match reply {
                Some(status) => self.accept(status, now),
                None => self.no_reply(),
            };
        }
        self.phase = Phase::AwaitStatus { deadline, reply };
        read(deadline - now)
    }

    /// Act on the answer to a status request.
    fn accept(&mut self, status: PrinterStatus, now: f64) -> Action {
        if let Err(failed) = self.check_error(&status) {
            return failed;
        }
        let loaded = status.media_width;
        let Some(label) = &self.label else {
            return Action::Connected { tape_mm: loaded };
        };
        if loaded != label.tape_mm {
            let needed = label.tape_mm;
            let found = match loaded {
                0 => "no tape".to_string(),
                mm => format!("{mm} mm tape"),
            };
            return self.fail(
                FailKind::WrongTape,
                format!("The printer has {found}, but this label needs {needed} mm"),
            );
        }
        let mut chunks = job::header();
        chunks.extend(job::empty_page(loaded, Position::First));
        self.send_page(chunks, Page::Lead, now, now)
    }

    /// Send the page for the label that is waiting.
    fn send_label(&mut self, now: f64) -> Action {
        let Some(label) = self.label.take() else {
            return self.fail(FailKind::Printer, "No label to print".into());
        };
        let position = if label.last {
            Position::Last
        } else {
            Position::Middle
        };
        self.job_started = true;
        let chunks = job::page(&label.lines, label.tape_mm, position);
        self.open = Some(label.tape_mm);
        self.send_page(chunks, Page::Label { last: label.last }, now, now)
    }

    fn send_page(&mut self, chunks: Vec<Vec<u8>>, page: Page, started: f64, now: f64) -> Action {
        self.send_next(chunks.into(), page, started, now)
    }

    fn send_next(
        &mut self,
        mut rest: VecDeque<Vec<u8>>,
        page: Page,
        started: f64,
        now: f64,
    ) -> Action {
        if now - started >= JOB_TIMEOUT_MS {
            return self.unconfirmed();
        }
        match rest.pop_front() {
            Some(chunk) => {
                self.phase = Phase::SendPage {
                    rest,
                    page,
                    started,
                };
                Action::Send(chunk)
            }
            None => {
                self.frames.clear();
                self.completion(page, started, false, now)
            }
        }
    }

    /// Only the "printing completed" report confirms a page: the printer can
    /// look ready between internal buffers, before the last lines print. A page
    /// with more to follow also waits for the printer to be ready for it.
    fn completion(&mut self, page: Page, started: f64, mut completed: bool, now: f64) -> Action {
        let ends_job = matches!(page, Page::Label { last: true } | Page::Closing);
        let mut ready = false;
        while let Some(popped) = self.pop_status() {
            let status = match popped {
                Ok(status) => status,
                Err(failed) => return failed,
            };
            if let Err(failed) = self.check_error(&status) {
                return failed;
            }
            if status.status_type == 0x01 {
                completed = true;
            } else if completed && status.is_waiting_to_receive() {
                ready = true;
            }
        }
        if completed && (ends_job || ready) {
            if ends_job {
                self.open = None;
            }
            return match page {
                Page::Lead => self.send_label(now),
                Page::Label { .. } | Page::Closing => Action::Printed,
            };
        }
        let remaining = JOB_TIMEOUT_MS - (now - started);
        if remaining <= 0.0 {
            return self.unconfirmed();
        }
        self.phase = Phase::AwaitPage {
            page,
            started,
            completed,
        };
        read(remaining)
    }
}

fn read(timeout_ms: f64) -> Action {
    Action::Read {
        timeout_ms: timeout_ms.ceil() as u32,
    }
}
