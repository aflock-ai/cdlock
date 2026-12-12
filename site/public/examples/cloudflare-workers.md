---
title: "cdlock example: Cloudflare Workers"
url: "https://cdlock.dev/#examples"
---

# Deploying to Cloudflare Workers

Today's workflow: An account-wide API token in secrets, handed to an action pinned by tag.

`cdlock check -profile github` gives it 4 refusals:

- line 13, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 13, `deploy-checkout`: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
- line 13, `uses-unpinned`: actions/checkout@v4 is not pinned to a full commit SHA; tags and branches move
- line 15, `uses-unpinned`: cloudflare/wrangler-action@v3 is not pinned to a full commit SHA; tags and branches move

## The workflow today

```yaml
# An account-wide API token in secrets, handed to an action pinned by tag.
name: deploy worker to cloudflare
on:
  push:
    branches: [main]
permissions:
  contents: read
jobs:
  deploy:
    runs-on: ubuntu-latest
    environment: production
    steps:
      - id: checkout
        uses: actions/checkout@v4
      - id: deploy
        uses: cloudflare/wrangler-action@v3
        with:
          apiToken: ${{ secrets.CLOUDFLARE_API_TOKEN }}
          accountId: ${{ secrets.CLOUDFLARE_ACCOUNT_ID }}
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/cloudflare-workers/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, takes a short credential, and deploys exactly that digest.
name: deploy worker to cloudflare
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
            worker.js
      - id: digest
        run: echo "digest=$(cat out/digest)" >> "$GITHUB_OUTPUT"
      - id: upload
        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9
        with:
          name: worker
          path: worker.js
  deploy:
    needs: [build]
    runs-on: ubuntu-latest
    environment: production
    permissions:
      contents: read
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
      - id: fetch
        uses: actions/download-artifact@9000827ccba6bdab643e8b6fd33ac0654aef8333
        with:
          name: worker
      - id: same-bytes
        name: the file deployed is the file verify proved
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
        run: echo "${DIGEST#sha256:}  worker.js" | sha256sum -c -
      - id: deploy
        env:
          CLOUDFLARE_API_TOKEN: ${{ secrets.CLOUDFLARE_API_TOKEN }}
          CLOUDFLARE_ACCOUNT_ID: ${{ vars.CLOUDFLARE_ACCOUNT_ID }}
        run: |
          curl --fail-with-body -sS -X PUT \
            "https://api.cloudflare.com/client/v4/accounts/$CLOUDFLARE_ACCOUNT_ID/workers/scripts/api" \
            -H "Authorization: Bearer $CLOUDFLARE_API_TOKEN" \
            -F 'metadata={"main_module":"worker.js","compatibility_date":"2026-11-01"};type=application/json' \
            -F 'worker.js=@worker.js;type=application/javascript+module'
```

## Walkthrough transcript

Cloudflare Workers. This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks four lines, each where the problem is: actions pinned by tag, a deploy job that checks out the repository, and a checkout that leaves the token on disk.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies worker.js against the production policy. It passes. Add one byte to worker.js, and it is refused.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/cloudflare-workers
