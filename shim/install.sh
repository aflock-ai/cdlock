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

if [ "${CDLOCK_MODE:-check}" = verify ]; then
  # verify mode runs the verifier binary, which carries the policy engine.
  if [ "$os/$arch" != linux/amd64 ]; then
    echo "::error title=cdlock::verify mode runs on linux/amd64 runners only"
    exit 1
  fi
  asset="cdlock-verifier_linux_amd64"
  want=$(jq -r '.verifier // ""' "$release")
else
  asset="cdlock_${os}_${arch}"
  want=$(jq -r --arg a "$asset" '.sha256[$a] // ""' "$release")
fi
if [ -z "$want" ]; then
  echo "::error title=cdlock::release $version has no pinned sha256 for $asset"
  exit 1
fi

dir="$RUNNER_TEMP/cdlock-bin"
mkdir -p "$dir"
curl -fsSL --retry 3 -o "$dir/cdlock" "https://github.com/aflock-ai/cdlock/releases/download/$version/$asset"
got=$( (command -v sha256sum >/dev/null && sha256sum "$dir/cdlock" || shasum -a 256 "$dir/cdlock") | cut -d' ' -f1)
if [ "$got" != "$want" ]; then
  echo "::error title=cdlock::$asset sha256 is $got, this action pins $want; refusing to run it"
  exit 1
fi
chmod +x "$dir/cdlock"
echo "CDLOCK_BIN=$dir/cdlock" >> "$GITHUB_ENV"
echo "cdlock $version ($asset, sha256 $got)"
