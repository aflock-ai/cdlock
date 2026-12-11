#!/usr/bin/env bash
# Installs the cdlock binary this action commit pins (shim/release.json) and
# refuses any binary whose sha256 differs. Pinning the action to a commit
# therefore pins the binary.
set -euo pipefail

release="$ACTION_PATH/shim/release.json"
version=$(jq -r '.version // ""' "$release")
if [ -z "$version" ]; then
  echo "::error title=cdlock::this commit of cdlock pins no release yet; pin the action to a released commit"
  exit 1
fi

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) echo "::error title=cdlock::unsupported runner OS $(uname -s)"; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) echo "::error title=cdlock::unsupported runner architecture $(uname -m)"; exit 1 ;;
esac

dir="$RUNNER_TEMP/cdlock-bin"
mkdir -p "$dir"

# fetch ASSET SHA256 NAME VAR: download one pinned release asset, refuse it
# unless its sha256 matches, and export its path as VAR.
fetch() {
  local asset=$1 want=$2 name=$3 var=$4
  if [ -z "$want" ]; then
    echo "::error title=cdlock::release $version has no pinned sha256 for $asset"
    exit 1
  fi
  curl -fsSL --retry 3 -o "$dir/$name" "https://github.com/aflock-ai/cdlock/releases/download/$version/$asset"
  local got
  got=$( (command -v sha256sum >/dev/null && sha256sum "$dir/$name" || shasum -a 256 "$dir/$name") | cut -d' ' -f1)
  if [ "$got" != "$want" ]; then
    echo "::error title=cdlock::$asset sha256 is $got, this action pins $want; refusing to run it"
    exit 1
  fi
  chmod +x "$dir/$name"
  echo "$var=$dir/$name" >> "$GITHUB_ENV"
  echo "cdlock $version ($asset, sha256 $got)"
}

# verify mode and the gate run the verifier binary, which carries the
# policy engine.
if [ "${CDLOCK_MODE:-check}" = verify ] || [ "${CDLOCK_GATE:-false}" = true ]; then
  if [ "$os/$arch" != linux/amd64 ]; then
    echo "::error title=cdlock::verify mode and the gate run on linux/amd64 runners only"
    exit 1
  fi
  fetch cdlock-verifier_linux_amd64 "$(jq -r '.verifier // ""' "$release")" cdlock-verifier CDLOCK_VERIFIER_BIN
fi
if [ "${CDLOCK_MODE:-check}" = verify ]; then
  echo "CDLOCK_BIN=$dir/cdlock-verifier" >> "$GITHUB_ENV"
else
  asset="cdlock_${os}_${arch}"
  fetch "$asset" "$(jq -r --arg a "$asset" '.sha256[$a] // ""' "$release")" cdlock CDLOCK_BIN
fi
