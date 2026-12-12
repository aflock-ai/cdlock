#!/bin/sh
#
# Install the cdlock CLI without Go.
#
#   curl -fsSL https://cdlock.dev/install.sh | sh
#
# It downloads the release binary for this OS and CPU from
# github.com/aflock-ai/cdlock/releases and refuses it unless its SHA-256 equals
# the hash pinned below. The pins are shim/release.json at the release commit:
# the same hashes the GitHub Action checks, produced by reproducible builds
# that CI rebuilds byte for byte. This script comes from cdlock.dev, so the
# pins protect you only if the script you run is this one: read it before you
# pipe it to sh. It never runs the binary it downloads, and never uses sudo.
#
# Environment:
#   CDLOCK_BIN_DIR    install directory (default: $HOME/.local/bin)
#   CDLOCK_BASE_URL   download origin (default: the GitHub release for VERSION)
#
# POSIX sh: under `curl | sh` the shebang is never read.
set -eu

VERSION="v0.1.2"
BASE="${CDLOCK_BASE_URL:-https://github.com/aflock-ai/cdlock/releases/download/$VERSION}"
BIN_DIR="${CDLOCK_BIN_DIR:-$HOME/.local/bin}"

fail() {
  printf 'cdlock install: %s\n' "$1" >&2
  exit 1
}

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) fail "no cdlock build for $(uname -s); with Go 1.27.4 or later: go install github.com/aflock-ai/cdlock/cmd/cdlock@latest" ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) fail "no cdlock build for $(uname -m); with Go 1.27.4 or later: go install github.com/aflock-ai/cdlock/cmd/cdlock@latest" ;;
esac

asset="cdlock_${os}_${arch}"
case "$asset" in
  cdlock_darwin_amd64) want="68be45c5d6e2260c31d2b2e71a46e95590416dc9afcb80a746a0779e458943b6" ;;
  cdlock_darwin_arm64) want="66a3d6b335bc8cd58eaad82e51266530c27e9573434923b1afcf7e2c1756a6f2" ;;
  cdlock_linux_amd64) want="55fc3c9e7eaff6425167ac54e4f01151525b5e38b0d1b210f131db8265cabcc5" ;;
  cdlock_linux_arm64) want="fd0b4c6b71592067b0c70201b78bf7ef8b9c2bb067cc6ef0759e404e07e93c4c" ;;
  *) fail "no pinned build for $asset" ;;
esac

if command -v sha256sum >/dev/null 2>&1; then
  sha() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum >/dev/null 2>&1; then
  sha() { shasum -a 256 "$1" | cut -d' ' -f1; }
else
  fail "needs sha256sum or shasum to check the download"
fi
command -v curl >/dev/null 2>&1 || fail "needs curl"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM

printf 'Downloading cdlock %s (%s)\n' "$VERSION" "$asset"
if ! curl -fsSL --retry 3 -o "$tmp/cdlock" "$BASE/$asset"; then
  fail "could not download $BASE/$asset. With Go 1.27.4 or later you can also run: go install github.com/aflock-ai/cdlock/cmd/cdlock@$VERSION"
fi

got=$(sha "$tmp/cdlock")
[ "$got" = "$want" ] || fail "$asset has SHA-256 $got, but $VERSION pins $want; refusing to install it"

mkdir -p "$BIN_DIR"
chmod 0755 "$tmp/cdlock"
mv "$tmp/cdlock" "$BIN_DIR/cdlock"
printf 'Installed %s/cdlock (%s, sha256 %s)\n' "$BIN_DIR" "$VERSION" "$got"

case ":$PATH:" in
  *":$BIN_DIR:"*) ;;
  # shellcheck disable=SC2016 # $PATH is printed literally, for the user to paste
  *) printf 'Add %s to your PATH, for example: export PATH="%s:$PATH"\n' "$BIN_DIR" "$BIN_DIR" ;;
esac
printf 'Next: cdlock check .github/workflows\n'
