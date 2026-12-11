#!/usr/bin/env bash
# Record every scene with asciinema (one cast per target) into casts/.
#   WALK=... REPO=... KUBECONFIG=... CDLOCK_ARCHIVISTA_TOKEN=... record.sh [TARGET...]
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$here/casts"
targets=("$@")
[ ${#targets[@]} -gt 0 ] || targets=(kubernetes gke helm aws-ecs aws-lambda elastic-beanstalk aws-s3-static-site gcp-cloud-run app-engine azure-container-apps azure-app-service cloudflare-workers vercel heroku fly-io terraform vm-systemd)
for t in "${targets[@]}"; do
  "$here/scenes.sh" prepare "$t"
  asciinema rec --headless --overwrite --window-size 120x40 --idle-time-limit 3 \
    --output-format asciicast-v2 -c "$here/scenes.sh play $t" "$here/casts/$t.cast" >/dev/null
  # The header records the command with its absolute path; keep it neutral.
  python3 -I - "$here/casts/$t.cast" "$t" <<'PY'
import json, sys
p, t = sys.argv[1], sys.argv[2]
lines = open(p).read().split("\n")
h = json.loads(lines[0]); h["command"] = "scenes.sh play " + t; lines[0] = json.dumps(h)
open(p, "w").write("\n".join(lines))
PY
  if grep -qE '/home/|/Users/|tenant/|eyJ[A-Za-z0-9_-]{20}' "$here/casts/$t.cast"; then
    echo "refusing $t: the cast names a local path, a tenant or a token" >&2; exit 1
  fi
  echo "recorded $t"
done
