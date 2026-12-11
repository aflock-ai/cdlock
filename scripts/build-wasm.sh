#!/usr/bin/env bash
# Build the browser checker cdlock.dev runs (cmd/cdlock-wasm) and copy Go's
# wasm_exec.js beside it. Same toolchain and flags as the release builds.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
out="$root/site/public/check"
mkdir -p "$out"
GOTOOLCHAIN=${GOTOOLCHAIN:-go1.27.4} GOOS=js GOARCH=wasm go build -trimpath -buildvcs=false \
  -ldflags "-s -w -buildid=" -o "$out/cdlock.wasm" "$root/cmd/cdlock-wasm"
cp "$(GOTOOLCHAIN=${GOTOOLCHAIN:-go1.27.4} go env GOROOT)/lib/wasm/wasm_exec.js" "$out/wasm_exec.js"
