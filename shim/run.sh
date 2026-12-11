#!/usr/bin/env bash
# Runs cdlock check, then cdlock refine against the signed policy if one is
# given. Inputs arrive as environment variables, never as interpolated text.
set -euo pipefail

bin="${CDLOCK_BIN:?install.sh did not run}"
cd "${GITHUB_WORKSPACE:-.}"
read -r -a paths <<< "${CDLOCK_PATHS:-.cdlock/workflows}"

status=0
"$bin" check -profile "${CDLOCK_PROFILE:-cdlock}" -format github -report "$CDLOCK_REPORT" "${paths[@]}" || status=$?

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
