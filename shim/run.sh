#!/usr/bin/env bash
# Runs cdlock check, then cdlock refine against the signed policy if one is
# given. Inputs arrive as environment variables, never as interpolated text.
set -euo pipefail

bin="${CDLOCK_BIN:?install.sh did not run}"
cd "${GITHUB_WORKSPACE:-.}"
read -r -a paths <<< "${CDLOCK_PATHS:-.cdlock/workflows}"

if [ "${CDLOCK_MODE:-check}" = verify ]; then
  # policy and policy-key are a path, or the content itself (from an
  # organization variable, which a pull request cannot change). Neither is
  # secret. The Archivista token, if any, stays in the environment.
  policy=${CDLOCK_POLICY:?verify mode needs policy}
  key=${CDLOCK_POLICY_KEY:?verify mode needs policy-key}
  case "$policy" in
    "{"*) printf '%s' "$policy" > "$RUNNER_TEMP/cdlock-policy.json"; policy="$RUNNER_TEMP/cdlock-policy.json" ;;
  esac
  case "$key" in
    "-----BEGIN"*) printf '%s\n' "$key" > "$RUNNER_TEMP/cdlock-policy-key.pem"; key="$RUNNER_TEMP/cdlock-policy-key.pem" ;;
  esac
  commitflag=()
  [ -n "${CDLOCK_COMMIT:-}" ] && commitflag=(-commit "$CDLOCK_COMMIT")
  archflag=()
  [ -n "${CDLOCK_ARCHIVISTA_URL:-}" ] && archflag=(-archivista "$CDLOCK_ARCHIVISTA_URL")
  exec "$bin" verify -policy "$policy" \
    -policy-key "$key" ${commitflag[@]+"${commitflag[@]}"} ${archflag[@]+"${archflag[@]}"} \
    -digest "${CDLOCK_DIGEST:?verify mode needs digest}" \
    -platform-url "${CDLOCK_PLATFORM_URL:-https://platform.testifysec.com}"
fi
if [ "${CDLOCK_MODE:-check}" = trust ]; then
  envflag=()
  [ -n "${CDLOCK_ENVIRONMENT:-}" ] && envflag=(-environment "$CDLOCK_ENVIRONMENT")
  if [ -n "${CDLOCK_ROLE_FILE:-}" ]; then
    # The role this job assumed must trust this repository, whatever the
    # repo input says.
    exec "$bin" trust ${envflag[@]+"${envflag[@]}"} -repo "${GITHUB_REPOSITORY:?}" \
      -owner-id "${GITHUB_REPOSITORY_OWNER_ID:-}" -repo-id "${GITHUB_REPOSITORY_ID:-}" "$CDLOCK_ROLE_FILE"
  fi
  repo="${CDLOCK_REPO:-${GITHUB_REPOSITORY:-}}"
  [ "$repo" = any ] && repo=""
  [ -n "$repo" ] && envflag+=(-repo "$repo")
  files=()
  for p in "${paths[@]}"; do
    if [ -d "$p" ]; then
      while IFS= read -r -d '' f; do files+=("$f"); done < <(find "$p" -maxdepth 1 -type f -name '*.json' -print0 | sort -z)
    else
      files+=("$p")
    fi
  done
  [ ${#files[@]} -gt 0 ] || { echo "::error title=cdlock::trust mode found no trust policy files in paths"; exit 2; }
  exec "$bin" trust ${envflag[@]+"${envflag[@]}"} -skip-non-trust "${files[@]}"
fi
if [ "${CDLOCK_MODE:-check}" != check ]; then
  echo "::error title=cdlock::mode must be check, trust or verify"
  exit 2
fi

status=0
"$bin" check -profile "${CDLOCK_PROFILE:-github}" -format github -report "$CDLOCK_REPORT" "${paths[@]}" || status=$?

if [ "$status" -eq 0 ] && [ -n "${CDLOCK_POLICY:-}" ]; then
  for p in "${paths[@]}"; do
    if [ -d "$p" ]; then
      # NUL-separated so file names with spaces or glob characters stay whole.
      while IFS= read -r -d '' f; do
        "$bin" refine -policy "$CDLOCK_POLICY" "$f" || status=$?
      done < <(find "$p" -maxdepth 1 -type f \( -name '*.yml' -o -name '*.yaml' \) -print0 | sort -z)
    else
      "$bin" refine -policy "$CDLOCK_POLICY" "$p" || status=$?
    fi
  done
fi
exit "$status"
