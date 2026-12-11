#!/usr/bin/env bash
# Off camera: build the four file artifacts the walkthrough films deploy
# (site.tar, worker.js, plan.tar, agentd), each from its own git repository,
# each signed by cilock as an enrolled platform agent and stored in the
# platform's Archivista. Writes <name>.digest next to each artifact.
#
#   WALK=~/walk site/walkthrough/build-artifacts.sh
set -euo pipefail
WALK=${WALK:?set WALK}
SRC=$WALK/src
ATT=$WALK/att
mkdir -p "$SRC" "$ATT"

repo() {  # repo NAME: a fresh git repository with one commit of the files already written
  (cd "$SRC/$1" && git init -q -b main && git add -A &&
    git -c user.name="acme dev" -c user.email=dev@example.com commit -qm "release" && git status --short >/dev/null )  # a fresh index: go build stamps VCS info and would otherwise rewrite it as a second product
}

build() {  # build NAME TARGET: cilock signs `make TARGET` as step build
  local name=$1 target=$2
  rm -f "$ATT/$name.att.json"*
  (cd "$SRC/$name" && cilock run -s build --material-manifest -o "$ATT/$name.att.json" -- make "$target")
  echo "sha256:$(sha256sum "$SRC/$name/$target" | cut -d' ' -f1)" > "$WALK/$target.digest"
}

rm -rf "$SRC"/{site,worker,infra,agentd,bundle,vercel}

mkdir -p "$SRC/site/public"
printf '<!doctype html><title>docs</title><h1>docs</h1>\n' > "$SRC/site/public/index.html"
printf 'site.tar: public/index.html\n\ttar --sort=name --mtime=@0 --owner=0 --group=0 -cf $@ -C public .\n' > "$SRC/site/Makefile"
repo site && build site site.tar

mkdir -p "$SRC/worker/src"
printf 'export default { fetch() { return new Response("ok"); } };\n' > "$SRC/worker/src/index.js"
printf 'worker.js: src/index.js\n\tcp src/index.js $@\n' > "$SRC/worker/Makefile"
repo worker && build worker worker.js

mkdir -p "$SRC/infra"
cat > "$SRC/infra/main.tf" <<'TF'
terraform {
  required_providers {
    random = { source = "hashicorp/random", version = "3.7.2" }
  }
}
resource "random_pet" "release" {}
TF
# The lock file is committed (deploys run init -lockfile=readonly); the
# provider cache and the binary plan live outside the checkout, so the
# signed step's only product is plan.tar.
(cd "$SRC/infra" && TF_DATA_DIR=$(mktemp -d) terraform init -input=false >/dev/null)
printf 'plan.tar: main.tf .terraform.lock.hcl\n\td=$$(mktemp -d) && TF_DATA_DIR=$$d terraform init -input=false -lockfile=readonly && TF_DATA_DIR=$$d terraform plan -input=false -out $$d/plan.tfplan && cp main.tf .terraform.lock.hcl $$d/ && tar --sort=name --mtime=@0 --owner=0 --group=0 -cf $@ -C $$d main.tf .terraform.lock.hcl plan.tfplan\n' > "$SRC/infra/Makefile"
printf 'plan.tar\nterraform.tfstate*\n' > "$SRC/infra/.gitignore"
repo infra && build infra plan.tar

mkdir -p "$SRC/agentd/cmd/agentd"
printf 'module example.com/agentd\n\ngo 1.24\n' > "$SRC/agentd/go.mod"
printf 'package main\n\nimport "fmt"\n\nfunc main() { fmt.Println("agentd") }\n' > "$SRC/agentd/cmd/agentd/main.go"
printf 'agentd: cmd/agentd/main.go\n\tCGO_ENABLED=0 go build -trimpath -o $@ ./cmd/agentd\n' > "$SRC/agentd/Makefile"
repo agentd && build agentd agentd

mkdir -p "$SRC/bundle/app"
printf 'web: ./server\n' > "$SRC/bundle/app/Procfile"
printf '#!/bin/sh\necho ok\n' > "$SRC/bundle/app/server"
printf 'deploy.zip: app/Procfile app/server\n\tcd app && TZ=UTC touch -t 198001010000 Procfile server && zip -X -q ../$@ Procfile server\n' > "$SRC/bundle/Makefile"
repo bundle && build bundle deploy.zip

mkdir -p "$SRC/vercel/out/static"
printf '<!doctype html><title>app</title><h1>app</h1>\n' > "$SRC/vercel/out/static/index.html"
printf 'vercel-output.tar: out/static/index.html\n\ttar --sort=name --mtime=@0 --owner=0 --group=0 -cf $@ -C out .\n' > "$SRC/vercel/Makefile"
repo vercel && build vercel vercel-output.tar

ls -l "$WALK"/*.digest
