---
title: "cdlock example: App Engine"
url: "https://cdlock.dev/#examples"
---

# Deploying to App Engine

Today's workflow: The google-github-actions/deploy-appengine README: OIDC, actions by tag, and App Engine builds the checked-out source.

`cdlock check -profile github` gives it 7 refusals:

- line 1, `permissions-missing`: set top-level permissions; the legacy default token can write to the repository
- line 7, `deploy-no-environment`: job deploy deploys (google-github-actions/auth@v3) but declares no environment:, so no required reviewer gates it, a cloud's OIDC trust cannot pin an environment, and any secret it reads is a repository secret any branch can read; give it environment: with required reviewers
- line 13, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 13, `deploy-checkout`: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
- line 13, `uses-unpinned`: actions/checkout@v4 is not pinned to a full commit SHA; tags and branches move
- line 15, `uses-unpinned`: google-github-actions/auth@v3 is not pinned to a full commit SHA; tags and branches move
- line 20, `uses-unpinned`: google-github-actions/deploy-appengine@v3 is not pinned to a full commit SHA; tags and branches move

## The workflow today

```yaml
# The google-github-actions/deploy-appengine README: OIDC, actions by tag, and App Engine builds the checked-out source.
name: deploy app to app engine
on:
  push:
    branches: [main]
jobs:
  deploy:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      id-token: write
    steps:
      - id: checkout
        uses: actions/checkout@v4
      - id: auth
        uses: google-github-actions/auth@v3
        with:
          workload_identity_provider: projects/123456789/locations/global/workloadIdentityPools/my-pool/providers/my-provider
          service_account: my-service-account@my-project.iam.gserviceaccount.com
      - id: deploy
        uses: google-github-actions/deploy-appengine@v3
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/app-engine/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, takes a short credential, and deploys exactly that digest.
# App Engine runs a prebuilt image only in the flexible environment
# (--image-url); the standard environment always builds from source.
name: deploy app to app engine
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
      id-token: write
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
      - id: auth
        uses: google-github-actions/auth@7c6bc770dae815cd3e89ee6cdf493a5fab2cc093
        with:
          workload_identity_provider: projects/123456789/locations/global/workloadIdentityPools/my-pool/providers/my-provider
          service_account: my-service-account@my-project.iam.gserviceaccount.com
      - id: deploy
        name: the service config lives in this reviewed file, not in a checkout
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
        run: |
          printf 'runtime: custom\nenv: flex\nservice: default\n' > app.yaml
          gcloud app deploy app.yaml --project my-project --quiet --promote --stop-previous-version \
            --version "d${DIGEST:7:20}" \
            --image-url "us-central1-docker.pkg.dev/my-project/app/app@$DIGEST"
```

## Walkthrough transcript

App Engine. This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks seven lines, each where the problem is: actions pinned by tag, a deploy job that checks out the repository, and a checkout that leaves the token on disk.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies the image the build signed against the production policy. It passes. An image nobody built through cilock is refused.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/app-engine
