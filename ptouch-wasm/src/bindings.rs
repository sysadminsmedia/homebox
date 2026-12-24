// SPDX-License-Identifier: GPL-3.0-or-later
//! JavaScript interface to [`Session`]. Actions cross as plain objects.

use wasm_bindgen::prelude::*;

use crate::session::{Action, Session};

#[wasm_bindgen]
#[derive(Default)]
pub struct PtouchSession(Session);

fn to_js(action: Action) -> Result<JsValue, JsValue> {
    let value = serde_wasm_bindgen::to_value(&action)?;
    if let Action::Send(data) = &action {
        js_sys::Reflect::set(
            &value,
            &"data".into(),
            &js_sys::Uint8Array::from(data.as_slice()),
        )?;
    }
    Ok(value)
}

#[wasm_bindgen]
impl PtouchSession {
    #[wasm_bindgen(constructor)]
    pub fn new() -> Self {
        Self::default()
    }

    #[wasm_bindgen(js_name = jobStarted)]
    pub fn job_started(&self) -> bool {
        self.0.job_started()
    }

    pub fn connect(&mut self, now: f64) -> Result<JsValue, JsValue> {
        to_js(self.0.connect(now))
    }

    pub fn print(
        &mut self,
        rgba: &[u8],
        width: u32,
        height: u32,
        tape_mm: u8,
        last: bool,
        now: f64,
    ) -> Result<JsValue, JsValue> {
        to_js(self.0.print(rgba, width, height, tape_mm, last, now))
    }

    pub fn finish(&mut self, now: f64) -> Result<JsValue, JsValue> {
        to_js(self.0.finish(now))
    }

    pub fn sent(&mut self, now: f64) -> Result<JsValue, JsValue> {
        to_js(self.0.sent(now))
    }

    pub fn data(&mut self, bytes: &[u8], now: f64) -> Result<JsValue, JsValue> {
        to_js(self.0.data(bytes, now))
    }

    pub fn timeout(&mut self, now: f64) -> Result<JsValue, JsValue> {
        to_js(self.0.timeout(now))
    }
}
