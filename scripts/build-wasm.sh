#!/usr/bin/env bash
# Build the browser checker cdlock.dev runs (cmd/cdlock-wasm) and copy Go's
# wasm_exec.js beside it. Same toolchain and flags as the release builds.
set -euo pipefail
# Exact toolchain: CI rebuilds this file and refuses any difference.
export GOTOOLCHAIN=go1.27.4
root=$(cd "$(dirname "$0")/.." && pwd)
out="$root/site/public/check"
mkdir -p "$out"
GOOS=js GOARCH=wasm go build -trimpath -buildvcs=false \
  -ldflags "-s -w -buildid=" -o "$out/cdlock.wasm" "$root/cmd/cdlock-wasm"
install -m 0644 "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$out/wasm_exec.js"
