#!/bin/sh
# Build the WASM package the frontend imports, into frontend/lib/ptouch/pkg.
set -eu
cd "$(dirname "$0")"

# The CLI must match the wasm-bindgen crate version exactly.
version=$(sed -n 's/^wasm-bindgen = "=\(.*\)"$/\1/p' Cargo.toml)
tool=target/tools/bin/wasm-bindgen
if ! "$tool" --version 2>/dev/null | grep -qx "wasm-bindgen $version"; then
  cargo install wasm-bindgen-cli --version "$version" --locked --root target/tools
fi

cargo build --release --locked --target wasm32-unknown-unknown
"$tool" --target web --out-dir ../frontend/lib/ptouch/pkg \
  target/wasm32-unknown-unknown/release/ptouch_wasm.wasm
