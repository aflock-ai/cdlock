#!/bin/sh
# Every aflock-ai/cdlock@SHA in the examples, docs and workflows must name a
# commit whose shim/release.json pins a release; otherwise the Action's
# install step refuses to run (this commit of cdlock pins no release yet),
# and anyone who copies the example gets a failing job.
set -eu
cd "$(dirname "$0")/.."
shas=$(grep -rhoE 'aflock-ai/cdlock@[0-9a-f]{40}' examples README.md site/agents site/public/*.html .github/workflows \
  | sed 's/.*@//' | sort -u)
[ -n "$shas" ] || { echo "no aflock-ai/cdlock pins found"; exit 1; }
bad=0
for sha in $shas; do
  if ! git cat-file -e "$sha^{commit}" 2>/dev/null; then
    git fetch -q --depth=1 origin "$sha" 2>/dev/null || true
  fi
  version=$(git show "$sha:shim/release.json" 2>/dev/null | sed -n 's/.*"version": *"\([^"]*\)".*/\1/p')
  if [ -z "$version" ]; then
    echo "aflock-ai/cdlock@$sha pins no release (shim/release.json has no version there)"
    bad=1
  else
    echo "ok   $sha  $version"
  fi
done
exit $bad
