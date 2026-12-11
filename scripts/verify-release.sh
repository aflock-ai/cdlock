#!/bin/sh
# Verify a cdlock release with cilock, offline.
#
#   scripts/verify-release.sh DIR TAG COMMIT [BINARY...]
#
# DIR holds the release assets: the binaries, cdlock-TAG.source-git.att.json,
# cdlock-TAG.build.att.json (and their -inventory.json sidecars),
# release-policy.json, fulcio-roots.pem and tsa-chain.pem. COMMIT is the full
# commit the tag points at. With no BINARY, every cdlock binary in DIR is
# checked. Exits non-zero on the first binary that does not verify.
#
# What passing means: release-policy.json carries a valid signature by
# POLICY_SIGNER, issued by the platform Fulcio; both envelopes were signed by
# aflock-ai/cdlock's release.yml on a tag push; the build step's command
# (scripts/release.sh verify) exited 0; and the binary's sha256 is one of the
# build step's products, for that commit.
set -eu

POLICY_SIGNER=${POLICY_SIGNER:-cole@testifysec.com}
POLICY_ISSUER=${POLICY_ISSUER:-https://platform.testifysec.com/fulcio/oidc}

[ $# -ge 3 ] || { sed -n '2,16p' "$0"; exit 2; }
dir=$1 tag=$2 commit=$3
shift 3
case "$commit" in
  *[!0-9a-f]*|"") echo "COMMIT must be a full lowercase sha1"; exit 2 ;;
esac
[ ${#commit} -eq 40 ] || { echo "COMMIT must be 40 hex characters"; exit 2; }
command -v cilock >/dev/null || { echo "cilock is not on PATH: https://cilock.dev"; exit 2; }

for f in release-policy.json fulcio-roots.pem tsa-chain.pem \
  "cdlock-$tag.source-git.att.json" "cdlock-$tag.build.att.json"; do
  [ -s "$dir/$f" ] || { echo "missing $dir/$f"; exit 1; }
done

bins=$*
if [ -z "$bins" ]; then
  bins=$(cd "$dir" && ls cdlock_* cdlock-verifier_* 2>/dev/null || true)
  [ -n "$bins" ] || { echo "no cdlock binaries in $dir"; exit 1; }
fi

# cilock takes the TSA chain one certificate per flag.
tsa=$(mktemp -d)
trap 'rm -r "$tsa"' EXIT
awk -v d="$tsa" '/-----BEGIN CERTIFICATE-----/{n++} n{print > (d "/cert-" n ".pem")}' "$dir/tsa-chain.pem"
set --
for c in "$tsa"/cert-*.pem; do set -- "$@" --policy-timestamp-servers "$c"; done

for b in $bins; do
  bin=$b
  [ -f "$bin" ] || bin=$dir/$b
  cilock verify "$bin" \
    --policy "$dir/release-policy.json" \
    --platform-url "" \
    --enable-archivista=false \
    -a "$dir/cdlock-$tag.source-git.att.json" \
    -a "$dir/cdlock-$tag.build.att.json" \
    --policy-ca-roots "$dir/fulcio-roots.pem" \
    "$@" \
    --policy-emails "$POLICY_SIGNER" \
    --policy-fulcio-oidc-issuer "$POLICY_ISSUER" \
    -s "sha1:$commit" >/dev/null 2>"$tsa/err" || {
      cat "$tsa/err"
      echo "FAIL $(basename "$bin"): does not verify against release-policy.json at $tag ($commit)"
      exit 1
    }
  echo "ok   $(basename "$bin")  sha256:$( (sha256sum "$bin" 2>/dev/null || shasum -a 256 "$bin") | cut -d' ' -f1)"
done
