---
title: "cdlock example: Amazon S3"
url: "https://cdlock.dev/#examples"
---

# Deploying to Amazon S3

`cdlock check -profile github` gives it 8 refusals:

- line 5, `permissions-broad`: permission *:write-all is broader than the whole workflow; grant write scopes on the job that needs them
- line 11, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 11, `deploy-checkout`: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
- line 11, `uses-unpinned`: actions/checkout@v4 is not pinned to a full commit SHA; tags and branches move
- line 13, `cache-in-deploy-file`: caches in a deploy file let a lower-trust run plant code a release restores (Ultralytics, mistralai)
- line 13, `uses-unpinned`: actions/setup-node@v4 is not pinned to a full commit SHA; tags and branches move
- line 18, `deploy-build`: a deploy job builds or installs nothing while it holds the credential; build in another job and hand over the artifact
- line 20, `uses-unpinned`: aws-actions/configure-aws-credentials@v4 is not pinned to a full commit SHA; tags and branches move

## The workflow today

```yaml
name: deploy docs site to s3
on:
  push:
    branches: [main]
permissions: write-all
jobs:
  deploy:
    runs-on: ubuntu-latest
    environment: docs
    steps:
      - id: checkout
        uses: actions/checkout@v4
      - id: node
        uses: actions/setup-node@v4
        with:
          node-version: "22"
          cache: npm
      - id: build
        run: npm ci && npm run build
      - id: aws
        uses: aws-actions/configure-aws-credentials@v4
        with:
          role-to-assume: arn:aws:iam::123456789012:role/docs-deploy
          aws-region: us-east-1
      - id: sync
        run: aws s3 sync dist/ s3://docs.example.com
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/aws-s3-static-site/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, takes a short credential, and deploys exactly that digest.
name: deploy docs site to s3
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
            site.tar
      - id: digest
        run: echo "digest=$(cat out/digest)" >> "$GITHUB_OUTPUT"
      - id: upload
        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9
        with:
          name: site
          path: site.tar
  deploy:
    needs: [build]
    runs-on: ubuntu-latest
    environment: production
    permissions:
      contents: read
      id-token: write
    concurrency:
      group: deploy-docs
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
          name: site
      - id: same-bytes
        name: the file deployed is the file verify proved
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
        run: echo "${DIGEST#sha256:}  site.tar" | sha256sum -c -
      - id: aws
        uses: aws-actions/configure-aws-credentials@dc15517bef6b1d2dbba9c6871a971c61ecfbc08e
        with:
          role-to-assume: arn:aws:iam::123456789012:role/docs-deploy-production
          role-duration-seconds: "900"
          aws-region: us-east-1
      - id: trust
        name: refuse to deploy if the role's live trust policy was loosened
        uses: aflock-ai/cdlock@072e0d96d287321b094b184eea0c2c5ad370e98f # v0.1.2
        with:
          mode: trust
          role-arn: arn:aws:iam::123456789012:role/docs-deploy-production
          environment: production
      - id: sync
        run: |
          mkdir dist && tar -xf site.tar -C dist
          aws s3 sync dist/ s3://docs.example.com --delete
```

## Walkthrough transcript

Amazon S3. This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks eight lines, each where the problem is: actions pinned by tag, a deploy job that builds code, and a build cache inside the deploy.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies site.tar against the production policy. It passes. Add one byte to site.tar, and it is refused. Then it checks the deploy role. Trusting only production, it passes; loosened to any branch, it is refused.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/aws-s3-static-site
