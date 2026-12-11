#!/usr/bin/env bash
# Reproducible release builds.
#
#   scripts/release.sh pin VERSION     build every target, write shim/release.json
#   scripts/release.sh verify          rebuild and refuse unless every sha256
#                                      matches shim/release.json
#   CDLOCK_DIST=DIR                    build into DIR instead of ./dist (the
#                                      release workflow builds in an empty
#                                      directory so the attested products are
#                                      only these binaries)
#   (The release workflow uploads in a separate job that holds the write
#    token and builds nothing; see .github/workflows/release.yml.)
#
# Pinning before tagging means the tagged commit already carries the hashes
# its action will check, and CI's rebuild has to reproduce them byte for byte.
set -euo pipefail

# The exact toolchain, so a rebuild on any machine reproduces the pinned bytes
# (go1.27.5 builds a different cdlock-verifier). go fetches it if missing.
export GOTOOLCHAIN=go1.27.4

root=$(cd "$(dirname "$0")/.." && pwd)
# go builds from the module: the release workflow runs this from an empty
# directory (CDLOCK_DIST), so a relative module lookup would fail.
cd "$root"
out="${CDLOCK_DIST:-$root/dist}"
targets="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64"

build() {
  local version=$1
  mkdir -p "$out"
  for t in $targets; do
    local os=${t%/*} arch=${t#*/}
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -buildvcs=false \
      -ldflags "-s -w -buildid= -X main.version=$version" \
      -o "$out/cdlock_${os}_${arch}" "$root/cmd/cdlock"
  done
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false \
    -ldflags "-s -w -buildid= -X main.version=$version" \
    -o "$out/cdlock-verifier_linux_amd64" "$root/cmd/cdlock-verifier"
}

sum() { (command -v sha256sum >/dev/null && sha256sum "$1" || shasum -a 256 "$1") | cut -d' ' -f1; }

case "${1:-}" in
  pin)
    version=${2:?usage: release.sh pin VERSION}
    build "$version"
    {
      printf '{\n  "version": "%s",\n  "sha256": {\n' "$version"
      first=1
      for f in "$out"/cdlock_*; do
        [ $first -eq 1 ] || printf ',\n'
        first=0
        printf '    "%s": "%s"' "$(basename "$f")" "$(sum "$f")"
      done
      printf '\n  },\n  "verifier": "%s"\n}\n' "$(sum "$out/cdlock-verifier_linux_amd64")"
    } > "$root/shim/release.json"
    cat "$root/shim/release.json"
    ;;
  verify)
    version=$(jq -r .version "$root/shim/release.json")
    [ -n "$version" ] || { echo "shim/release.json pins no version"; exit 1; }
    build "$version"
    bad=0
    for f in "$out"/cdlock_*; do
      want=$(jq -r --arg a "$(basename "$f")" '.sha256[$a]' "$root/shim/release.json")
      got=$(sum "$f")
      if [ "$want" != "$got" ]; then echo "$(basename "$f"): built $got, pinned $want"; bad=1; fi
    done
    want=$(jq -r .verifier "$root/shim/release.json"); got=$(sum "$out/cdlock-verifier_linux_amd64")
    if [ "$want" != "$got" ]; then echo "cdlock-verifier: built $got, pinned $want"; bad=1; fi
    [ $bad -eq 0 ] || { echo "release build is not reproducible against shim/release.json"; exit 1; }
    echo "reproduced $version"
    ;;
  *)
    sed -n '2,14p' "$0"; exit 2 ;;
esac
