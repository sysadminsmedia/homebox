// SPDX-License-Identifier: GPL-3.0-or-later
// SPDX-FileCopyrightText: 2026 Huang Rui <vowstar@gmail.com>
// SPDX-FileCopyrightText: Dominic Radermacher and the ptouch-print contributors
//
// Ported from ptouch-rs, crates/ptouch-core/src/session.rs (`init`,
// `read_bluetooth_status`, `receive_print_status_bounded` and
// `print_status_is_ready`), as a state machine for a host that cannot block.

//! The PT-D610BT print sequence with no I/O.
//!
//! The host calls [`Session::connect`] or [`Session::print`], then carries out
//! the returned [`Action`] and reports back: [`Session::sent`] after a `Send`,
//! [`Session::data`] or [`Session::timeout`] after a `Read`. `now` is any
//! monotonic clock in milliseconds.

use std::collections::VecDeque;

use ptouch_core::protocol::{self, JobOptions};
use ptouch_core::status::{PrinterStatus, STATUS_PACKET_SIZE};

use crate::raster::raster_lines;

const DRAIN_TIMEOUT_MS: u32 = 100;
const DRAIN_LIMIT: usize = 4096;
const STATUS_TIMEOUT_MS: f64 = 10_000.0;
const PRINT_IDLE_TIMEOUT_MS: f64 = 30_000.0;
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

/// A label waiting for the printer to report that it can take it.
struct Label {
    lines: Vec<Vec<u8>>,
    tape_mm: u8,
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
    SendNotify {
        tape_mm: u8,
    },
    SendJob {
        rest: VecDeque<Vec<u8>>,
        started: f64,
    },
    AwaitReady {
        started: f64,
        last_data: f64,
        waiting_for_cut: bool,
    },
}

pub struct Session {
    phase: Phase,
    frames: Vec<u8>,
    /// Set while a print is in progress; `None` while connecting.
    label: Option<Label>,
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
        self.job_started = false;
        self.frames.clear();
        self.phase = Phase::Drain { seen: 0 };
        Action::Read {
            timeout_ms: DRAIN_TIMEOUT_MS,
        }
    }

    /// Print one label on a connected printer. `rgba` is the label image.
    pub fn print(
        &mut self,
        rgba: &[u8],
        width: u32,
        height: u32,
        tape_mm: u8,
        _now: f64,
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
        self.label = Some(Label { lines, tape_mm });
        self.request_status()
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
            Phase::SendNotify { tape_mm } => Action::Connected { tape_mm },
            Phase::SendJob { rest, started } => self.send_next(rest, started, now),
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
            Phase::AwaitReady {
                started,
                last_data,
                waiting_for_cut,
            } => {
                let last_data = if bytes.is_empty() { last_data } else { now };
                self.frames.extend_from_slice(bytes);
                self.completion(started, last_data, waiting_for_cut, now)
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
            Phase::AwaitReady { .. } => self.unconfirmed(),
            _ => self.fail(FailKind::Printer, "No reply was expected".into()),
        }
    }

    fn fail(&mut self, kind: FailKind, message: String) -> Action {
        self.phase = Phase::Idle;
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

    /// Fail on an error or power-off report; otherwise say whether the printer
    /// is waiting for the next page.
    fn check_ready(&mut self, status: &PrinterStatus) -> Result<bool, Action> {
        if status.has_error() || status.status_type == 0x02 {
            return Err(self.fail(FailKind::Printer, status.error_description()));
        }
        if status.status_type == 0x04 {
            return Err(self.fail(FailKind::Printer, "Printer turned off".into()));
        }
        Ok(status.is_waiting_to_receive())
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
        if let Err(failed) = self.check_ready(&status) {
            return failed;
        }
        let loaded = status.media_width;
        let Some(label) = self.label.take() else {
            self.phase = Phase::SendNotify { tape_mm: loaded };
            return Action::Send(protocol::cmd_auto_status_notification(true));
        };
        if loaded != label.tape_mm {
            let found = match loaded {
                0 => "no tape".to_string(),
                mm => format!("{mm} mm tape"),
            };
            return self.fail(
                FailKind::WrongTape,
                format!(
                    "The printer has {found}, but this label needs {} mm",
                    label.tape_mm
                ),
            );
        }
        let job = protocol::build_print_job(
            &label.lines,
            ptouch_core::pt_d610bt_bluetooth_flags(),
            &JobOptions {
                media_width: loaded,
                ..JobOptions::default()
            },
        );
        self.job_started = true;
        let mut rest: VecDeque<_> = job.into();
        let first = rest.pop_front().unwrap_or_default();
        self.phase = Phase::SendJob { rest, started: now };
        Action::Send(first)
    }

    fn send_next(&mut self, mut rest: VecDeque<Vec<u8>>, started: f64, now: f64) -> Action {
        if now - started >= JOB_TIMEOUT_MS {
            return self.unconfirmed();
        }
        match rest.pop_front() {
            Some(chunk) => {
                self.phase = Phase::SendJob { rest, started };
                Action::Send(chunk)
            }
            None => {
                self.frames.clear();
                self.completion(started, now, false, now)
            }
        }
    }

    fn completion(
        &mut self,
        started: f64,
        last_data: f64,
        mut waiting_for_cut: bool,
        now: f64,
    ) -> Action {
        while let Some(popped) = self.pop_status() {
            let status = match popped {
                Ok(status) => status,
                Err(failed) => return failed,
            };
            if status.is_cut_wait_started() {
                waiting_for_cut = true;
            } else if status.is_cut_wait_finished() {
                waiting_for_cut = false;
            }
            match self.check_ready(&status) {
                Ok(true) => {
                    self.label = None;
                    return Action::Printed;
                }
                Ok(false) => {}
                Err(failed) => return failed,
            }
        }
        let total = JOB_TIMEOUT_MS - (now - started);
        // Nothing arrives while the printer waits for the tape to be cut.
        let idle = if waiting_for_cut {
            PRINT_IDLE_TIMEOUT_MS
        } else {
            PRINT_IDLE_TIMEOUT_MS - (now - last_data)
        };
        if total <= 0.0 || idle <= 0.0 {
            return self.unconfirmed();
        }
        self.phase = Phase::AwaitReady {
            started,
            last_data,
            waiting_for_cut,
        };
        read(idle.min(total))
    }
}

fn read(timeout_ms: f64) -> Action {
    Action::Read {
        timeout_ms: timeout_ms.ceil() as u32,
    }
}
