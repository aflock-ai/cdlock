#!/usr/bin/env bash
# Decides whether this run signs an attestation. attest: "true" always does
# (and fails if the platform will not take it), "false" never does, and
# "auto" (the default) does only when the platform says this repository is
# bound to exactly one product: the same read-only resolve-binding question
# cilock asks first, with the job's own OIDC token. An unenrolled repository
# gets a working, unsigned check and one notice saying how to enroll.
set -euo pipefail

out() { echo "attest=$1" >> "$GITHUB_OUTPUT"; }
mode=${CDLOCK_ATTEST:-auto}
case "$mode" in
  true | false) out "$mode"; exit 0 ;;
  auto) ;;
  *) echo "::error title=cdlock::attest must be auto, true or false, not \"$mode\""; exit 2 ;;
esac

platform=${CDLOCK_PLATFORM_URL:-https://platform.testifysec.com}
platform=${platform%/}
unsigned() {
  echo "::notice title=cdlock::$1 The check ran without a signed attestation. To sign one, enroll this repository in the TestifySec platform (cilock trust github ${GITHUB_REPOSITORY:-OWNER/REPO}); set attest: \"false\" to silence this notice. Signed evidence is kept 7 days on Developer, and for audits such as SOC 2 on Platform: https://cdlock.dev/pricing"
  out false
  exit 0
}
case "$platform" in https://*) ;; *) unsigned "platform-url is not https." ;; esac
if [ -z "${ACTIONS_ID_TOKEN_REQUEST_URL:-}" ] || [ -z "${ACTIONS_ID_TOKEN_REQUEST_TOKEN:-}" ]; then
  unsigned "This job has no OIDC token (it needs permissions: id-token: write)."
fi

audience=$(curl -fsS --max-time 15 "$platform/.well-known/judge-configuration" | jq -r '.oidc_login_audience // empty') ||
  unsigned "The platform's discovery document could not be read."
[ -n "$audience" ] || unsigned "The platform's discovery document names no login audience."

token=$(curl -fsS --max-time 15 -H "Authorization: bearer $ACTIONS_ID_TOKEN_REQUEST_TOKEN" \
  "$ACTIONS_ID_TOKEN_REQUEST_URL&audience=$(jq -rn --arg a "$audience" '$a|@uri')" | jq -r '.value // empty') ||
  unsigned "GitHub would not issue an OIDC token for the platform."
[ -n "$token" ] || unsigned "GitHub issued an empty OIDC token."

body='{}'
[ -n "${CDLOCK_PRODUCT:-}" ] && body=$(jq -cn --arg p "$CDLOCK_PRODUCT" '{product_id: $p}')
code=$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' -X POST \
  -H "Authorization: Bearer $token" -H "Content-Type: application/json" \
  --data "$body" "$platform/api/auth/resolve-binding") || code=000
unset token
if [ "$code" = 200 ]; then
  out true
else
  unsigned "This repository is not bound to a product on $platform (resolve-binding answered $code)."
fi
