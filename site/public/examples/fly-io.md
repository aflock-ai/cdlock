---
title: "cdlock example: Fly.io"
url: "https://cdlock.dev/#examples"
---

# Deploying to Fly.io

Today's workflow: The Fly.io continuous-deployment guide: a never-expiring deploy token in a repository secret, flyctl from a branch-pinned action, Fly builds the checked-out source.

`cdlock check -profile github` gives it 7 refusals:

- line 1, `permissions-missing`: set top-level permissions; the legacy default token can write to the repository
- line 8, `deploy-no-environment`: job deploy deploys (flyctl deploy) but declares no environment:, so no required reviewer gates it, a cloud's OIDC trust cannot pin an environment, and any secret it reads is a repository secret any branch can read; give it environment: with required reviewers
- line 13, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 13, `deploy-checkout`: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
- line 13, `uses-unpinned`: actions/checkout@v4 is not pinned to a full commit SHA; tags and branches move
- line 14, `uses-unpinned`: superfly/flyctl-actions/setup-flyctl@master is not pinned to a full commit SHA; tags and branches move
- line 15, `secrets-reference`: secrets.FLY_API_TOKEN: read outside a deploy job (one with environment:); a workflow pushed to any branch can read a repository secret, so store it as an environment secret behind a required reviewer and read it only there, or replace it with OIDC

## The workflow today

```yaml
# The Fly.io continuous-deployment guide: a never-expiring deploy token in a repository secret, flyctl from a branch-pinned action, Fly builds the checked-out source.
name: Fly Deploy
on:
  push:
    branches:
      - main
jobs:
  deploy:
    name: Deploy app
    runs-on: ubuntu-latest
    concurrency: deploy-group
    steps:
      - uses: actions/checkout@v4
      - uses: superfly/flyctl-actions/setup-flyctl@master
      - run: flyctl deploy --remote-only
        env:
          FLY_API_TOKEN: ${{ secrets.FLY_API_TOKEN }}
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/fly-io/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, copies exactly those bytes to Fly's registry and points
# each Machine at that digest through the Machines API.
# flyctl is not on the runner and installing it would run unverified code
# beside the token, so this uses skopeo (preinstalled) and curl. Fly has no
# OIDC federation for GitHub, so the credential is an environment secret: a
# deploy token for this one app with a short expiry
# (fly tokens create deploy --expiry 168h), behind a required reviewer.
name: Fly Deploy
on:
  push:
    branches: [main]
permissions:
  contents: read
jobs:
  build:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      packages: write
      id-token: write
    outputs:
      digest: ${{ steps.digest.outputs.digest }}
    steps:
      - id: checkout
        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1
        with:
          persist-credentials: "false"
      - id: build
        name: build and attest
        uses: aflock-ai/cilock-action@833376bce2d638e8b3b3379d2937158953b27cae
        with:
          step: build
          argv: |
            make
            push-image
      - id: digest
        run: echo "digest=$(cat out/digest)" >> "$GITHUB_OUTPUT"
  deploy:
    needs: [build]
    runs-on: ubuntu-latest
    environment: production
    permissions:
      contents: read
      packages: read
    concurrency:
      group: deploy-production
      cancel-in-progress: false
    steps:
      - id: verify
        uses: aflock-ai/cdlock@072e0d96d287321b094b184eea0c2c5ad370e98f # v0.1.2
        with:
          mode: verify
          digest: ${{ needs.build.outputs.digest }}
          policy: ${{ vars.CDLOCK_POLICY }}
          policy-key: ${{ vars.CDLOCK_POLICY_KEY }}
          archivista-token: ${{ secrets.CDLOCK_ARCHIVISTA_TOKEN }}
      - id: deploy
        name: copy the verified digest to Fly and roll each Machine onto it
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
          GHCR_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          FLY_API_TOKEN: ${{ secrets.FLY_API_TOKEN }}
        run: |
          skopeo copy --preserve-digests \
            --src-creds "$GITHUB_ACTOR:$GHCR_TOKEN" --dest-creds "x:$FLY_API_TOKEN" \
            "docker://ghcr.io/example/app@$DIGEST" "docker://registry.fly.io/example-app:deploy-${DIGEST#sha256:}"
          api=https://api.machines.dev/v1/apps/example-app/machines
          for id in $(curl --fail-with-body -sS -H "Authorization: Bearer $FLY_API_TOKEN" "$api" | jq -r '.[].id'); do
            config=$(curl --fail-with-body -sS -H "Authorization: Bearer $FLY_API_TOKEN" "$api/$id" \
              | jq --arg img "registry.fly.io/example-app@$DIGEST" '{config: (.config | .image = $img)}')
            iid=$(curl --fail-with-body -sS -X POST -H "Authorization: Bearer $FLY_API_TOKEN" \
              -H "Content-Type: application/json" -d "$config" "$api/$id" | jq -r .instance_id)
            curl --fail-with-body -sS -H "Authorization: Bearer $FLY_API_TOKEN" \
              "$api/$id/wait?instance_id=$iid&state=started&timeout=60"
          done
```

## Walkthrough transcript

Fly.io. This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks seven lines, each where the problem is: actions pinned by tag, a secret readable outside the deploy job, and a deploy job that checks out the repository.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies the image the build signed against the production policy. It passes. An image nobody built through cilock is refused.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/fly-io
