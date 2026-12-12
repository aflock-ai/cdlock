---
title: "cdlock example: Vercel"
url: "https://cdlock.dev/#examples"
---

# Deploying to Vercel

Today's workflow: The Vercel guide for GitHub Actions: a personal token in repository secrets, vercel@latest installed by npm, build and deploy in one job.

`cdlock check -profile github` gives it 12 refusals:

- line 1, `permissions-missing`: set top-level permissions; the legacy default token can write to the repository
- line 11, `deploy-no-environment`: job Deploy-Production deploys (vercel deploy) but declares no environment:, so no required reviewer gates it, a cloud's OIDC trust cannot pin an environment, and any secret it reads is a repository secret any branch can read; give it environment: with required reviewers
- line 14, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 14, `deploy-checkout`: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
- line 14, `uses-unpinned`: actions/checkout@v4 is not pinned to a full commit SHA; tags and branches move
- line 15, `deploy-build`: a deploy job builds or installs nothing while it holds the credential; build in another job and hand over the artifact
- line 17, `run-interpolation`: ${{ }} in run: is expanded before the shell parses it; pass the value through env: and read "$NAME"
- line 17, `secrets-reference`: secrets.VERCEL_TOKEN: read outside a deploy job (one with environment:); a workflow pushed to any branch can read a repository secret, so store it as an environment secret behind a required reviewer and read it only there, or replace it with OIDC
- line 19, `run-interpolation`: ${{ }} in run: is expanded before the shell parses it; pass the value through env: and read "$NAME"
- line 19, `secrets-reference`: secrets.VERCEL_TOKEN: read outside a deploy job (one with environment:); a workflow pushed to any branch can read a repository secret, so store it as an environment secret behind a required reviewer and read it only there, or replace it with OIDC
- line 21, `run-interpolation`: ${{ }} in run: is expanded before the shell parses it; pass the value through env: and read "$NAME"
- line 21, `secrets-reference`: secrets.VERCEL_TOKEN: read outside a deploy job (one with environment:); a workflow pushed to any branch can read a repository secret, so store it as an environment secret behind a required reviewer and read it only there, or replace it with OIDC

## The workflow today

```yaml
# The Vercel guide for GitHub Actions: a personal token in repository secrets, vercel@latest installed by npm, build and deploy in one job.
name: Vercel Production Deployment
env:
  VERCEL_ORG_ID: ${{ secrets.VERCEL_ORG_ID }}
  VERCEL_PROJECT_ID: ${{ secrets.VERCEL_PROJECT_ID }}
on:
  push:
    branches:
      - main
jobs:
  Deploy-Production:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Install Vercel CLI
        run: npm install --global vercel@latest
      - name: Pull Vercel Environment Information
        run: vercel pull --yes --environment=production --token=${{ secrets.VERCEL_TOKEN }}
      - name: Build Project Artifacts
        run: vercel build --prod --token=${{ secrets.VERCEL_TOKEN }}
      - name: Deploy Project Artifacts to Vercel
        run: vercel deploy --prebuilt --prod --token=${{ secrets.VERCEL_TOKEN }}
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/vercel/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, checks the downloaded file is those bytes, and uploads
# that prebuilt output through the Vercel REST API (what
# `vercel deploy --prebuilt` does).
# The build runs `vercel build --prod` with a committed .vercel/project.json
# and no token, so build-time environment values come from vars, not from
# `vercel pull`; runtime secrets stay in the Vercel project. The Vercel CLI
# is not on the runner and installing it would run unverified code beside
# the token, so the deploy uses curl. Vercel has no OIDC federation for
# GitHub, so the credential is an environment secret: a token scoped to this
# team with an expiry, behind a required reviewer.
name: Vercel Production Deployment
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
            vercel-output.tar
      - id: digest
        run: echo "digest=$(cat out/digest)" >> "$GITHUB_OUTPUT"
      - id: upload
        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9
        with:
          name: vercel-output
          path: vercel-output.tar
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
          name: vercel-output
      - id: same-bytes
        name: the file deployed is the file verify proved
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
        run: echo "${DIGEST#sha256:}  vercel-output.tar" | sha256sum -c -
      - id: deploy
        env:
          VERCEL_TOKEN: ${{ secrets.VERCEL_TOKEN }}
          VERCEL_ORG_ID: ${{ vars.VERCEL_ORG_ID }}
          VERCEL_PROJECT_ID: ${{ vars.VERCEL_PROJECT_ID }}
        run: |
          mkdir out && tar -xf vercel-output.tar -C out && cd out
          files='[]'
          while IFS= read -r -d '' f; do
            sha=$(sha1sum "$f" | cut -d' ' -f1)
            size=$(stat -c %s "$f")
            curl --fail-with-body -sS -X POST "https://api.vercel.com/v2/files?teamId=$VERCEL_ORG_ID" \
              -H "Authorization: Bearer $VERCEL_TOKEN" -H "Content-Type: application/octet-stream" \
              -H "x-now-digest: $sha" -H "x-now-size: $size" --data-binary "@$f"
            files=$(jq --arg f "${f#./}" --arg s "$sha" --argjson n "$size" '. + [{file: $f, sha: $s, size: $n}]' <<<"$files")
          done < <(find ./.vercel/output -type f -print0)
          jq -n --argjson files "$files" --arg p "$VERCEL_PROJECT_ID" \
            '{name: "app", project: $p, target: "production", files: $files}' > ../deployment.json
          curl --fail-with-body -sS -X POST "https://api.vercel.com/v13/deployments?prebuilt=1&teamId=$VERCEL_ORG_ID" \
            -H "Authorization: Bearer $VERCEL_TOKEN" -H "Content-Type: application/json" --data-binary @../deployment.json
```

## Walkthrough transcript

Vercel. This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks ten lines, each where the problem is: a secret readable outside the deploy job, workflow input pasted into a shell command, and a deploy job that builds code.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies vercel-output.tar against the production policy. It passes. Add one byte to vercel-output.tar, and it is refused.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/vercel
