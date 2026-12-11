#!/usr/bin/env bash
# The walkthrough films on cdlock.dev are recordings of this script.
#
#   scenes.sh prepare TARGET   off camera: lay out $WALK/scenes/TARGET
#   scenes.sh play TARGET      on camera: run the scene in that directory
#
# play prints every command it runs, exactly, before running it (`run` is
# this script's helper, not part of cdlock). Lines starting with # are the
# narration. Nothing is simulated: check, verify, trust, kubectl and helm run
# for real against the TestifySec platform's Archivista and a k3s cluster
# running cdlock's admission webhook.
#
# Environment: WALK (the work area made by build-artifacts.sh, with the
# signed artifacts, bin/cdlock, bin/cdlock-verifier and pol/), REPO (this
# repository), KUBECONFIG for the cluster, CDLOCK_ARCHIVISTA_TOKEN.
set -uo pipefail
WALK=${WALK:?set WALK}
REPO=${REPO:?set REPO}
IMAGE_REPO=localhost:5555/cdlock-svc
IMAGE_GOOD=sha256:4377a035022b21645dabf6d13bc14ab83968b0efcd6f07c58b76ad2dffa16582
IMAGE_UNSIGNED=sha256:7b3e5170a3de45041a9d15d4af3effe6fa53d12ec5effc5e8c576846188dfcf7

declare -A KIND=(
  [kubernetes]=cluster [helm]=helm
  [aws-ecs]=image-aws [aws-lambda]=image-aws [gcp-cloud-run]=image [azure-container-apps]=image
  [aws-s3-static-site]=file-aws [terraform]=file-aws
  [cloudflare-workers]=file [vm-systemd]=file
  [gke]=image [app-engine]=image [azure-app-service]=image [heroku]=image [fly-io]=image
  [elastic-beanstalk]=file-aws [vercel]=file
)
declare -A FILE=([aws-s3-static-site]=site.tar [terraform]=plan.tar [cloudflare-workers]=worker.js [vm-systemd]=agentd
  [elastic-beanstalk]=deploy.zip [vercel]=vercel-output.tar)
declare -A SRC=([site.tar]=site [plan.tar]=infra [worker.js]=worker [agentd]=agentd [deploy.zip]=bundle [vercel-output.tar]=vercel)

t=${2:?target}
kind=${KIND[$t]:?unknown target $t}
dir=$WALK/scenes/$t

prepare() {
  rm -rf "$dir" && mkdir -p "$dir" && cd "$dir" || exit 2
  grep -v -E '^# (profile|expect):' "$REPO/examples/$t/github.yml" > deploy.yml
  cp "$REPO/examples/$t/hardened.yml" deploy.hardened.yml
  cp "$WALK/pol/policy-signer.pem" .
  case $kind in
    file*) cp "$WALK/pol/deploy-file.signed.json" policy.signed.json
           cp "$WALK/src/${SRC[${FILE[$t]}]}/${FILE[$t]}" . ;;
    *) cp "$WALK/pol/deploy-api.signed.json" policy.signed.json ;;
  esac
  if [ "$kind" = helm ]; then
    mkdir -p charts/web/templates
    printf 'apiVersion: v2\nname: web\nversion: 1.4.0\n' > charts/web/Chart.yaml
    printf 'image:\n  repository: %s\n  digest: ""\n' "$IMAGE_REPO" > charts/web/values.yaml
    cat > charts/web/templates/deployment.yaml <<'YAML'
apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
spec:
  replicas: 1
  selector:
    matchLabels: {app: web}
  template:
    metadata:
      labels: {app: web}
    spec:
      containers:
        - name: web
          image: "{{ .Values.image.repository }}@{{ .Values.image.digest }}"
YAML
  fi
  kubectl -n prod-api delete deployment api web --ignore-not-found >/dev/null 2>&1
  helm -n prod-api uninstall web >/dev/null 2>&1 || true
}

say() { printf '\033[2m# %s\033[0m\n' "$*"; sleep 1.4; }
run() { printf '\033[1m$ %s\033[0m\n' "$*"; sleep 0.8; eval "$*"; printf '\n'; sleep 2; }

play() {
  cd "$dir" || exit 2
  export PATH=$WALK/bin:$PATH
  say "today's deploy workflow"
  run cdlock check -profile github deploy.yml
  say "the same deploy, hardened: build signs, deploy verifies"
  run cdlock check -profile github deploy.hardened.yml
  case $kind in
    file*)
      f=${FILE[$t]}
      say "the deploy job verifies $f before it ships it"
      run "D=sha256:\$(sha256sum $f | cut -d' ' -f1)"
      run cdlock-verifier verify -digest \$D -policy policy.signed.json -policy-key policy-signer.pem
      say "one byte added, and the deploy stops"
      run "printf x >> $f && D=sha256:\$(sha256sum $f | cut -d' ' -f1)"
      run cdlock-verifier verify -digest \$D -policy policy.signed.json -policy-key policy-signer.pem
      ;;
    *)
      say "the deploy job verifies the image digest before it deploys"
      run "IMG=$IMAGE_REPO GOOD=$IMAGE_GOOD"
      run cdlock-verifier verify -digest \$IMG@\$GOOD -policy policy.signed.json -policy-key policy-signer.pem
      say "an image nobody built through cilock"
      run "UNSIGNED=$IMAGE_UNSIGNED"
      run cdlock-verifier verify -digest \$IMG@\$UNSIGNED -policy policy.signed.json -policy-key policy-signer.pem
      ;;
  esac
  case $kind in
    *-aws)
      say "the role the deploy assumes trusts only this repo's production environment"
      run cdlock trust generate -repo acme/api -environment production -account 123456789012 \> role.json
      run cdlock trust -environment production -repo acme/api role.json
      say "someone loosens the trust policy to any branch"
      run "sed 's/:environment:production/:*/' role.json > loosened.json"
      run cdlock trust -environment production -repo acme/api loosened.json
      ;;
    cluster)
      say "in the cluster, cdlock's admission webhook checks the same evidence"
      run kubectl -n prod-api create deployment api --image=\$IMG@\$GOOD
      run kubectl -n prod-api set image deployment/api cdlock-svc=\$IMG@\$UNSIGNED
      run kubectl -n prod-api set image deployment/api cdlock-svc=\$IMG:v6
      ;;
    helm)
      say "helm installs into a namespace cdlock's admission webhook enforces"
      run helm upgrade --install web charts/web -n prod-api --set image.digest=\$GOOD
      run helm upgrade --install web charts/web -n prod-api --set image.digest=\$UNSIGNED
      ;;
  esac
}

case ${1:-} in
  prepare) prepare ;;
  play) play ;;
  *) echo "usage: scenes.sh prepare|play TARGET" >&2; exit 2 ;;
esac
