---
title: "cdlock example: AWS Lambda"
url: "https://cdlock.dev/#examples"
---

# Deploying to AWS Lambda

`cdlock check -profile github` gives it 7 refusals:

- line 15, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 15, `deploy-checkout`: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
- line 15, `uses-unpinned`: actions/checkout@v4 is not pinned to a full commit SHA; tags and branches move
- line 17, `cache-in-deploy-file`: caches in a deploy file let a lower-trust run plant code a release restores (Ultralytics, mistralai)
- line 17, `uses-unpinned`: actions/setup-python@v5 is not pinned to a full commit SHA; tags and branches move
- line 22, `uses-unpinned`: aws-actions/configure-aws-credentials@v4 is not pinned to a full commit SHA; tags and branches move
- line 27, `deploy-build`: a deploy job builds or installs nothing while it holds the credential; build in another job and hand over the artifact

## The workflow today

```yaml
name: deploy function to lambda
on:
  push:
    branches: [main]
permissions:
  contents: read
jobs:
  deploy:
    runs-on: ubuntu-latest
    environment: production
    permissions:
      id-token: write
      contents: read
    steps:
      - id: checkout
        uses: actions/checkout@v4
      - id: python
        uses: actions/setup-python@v5
        with:
          python-version: "3.13"
          cache: pip
      - id: aws
        uses: aws-actions/configure-aws-credentials@v4
        with:
          role-to-assume: arn:aws:iam::123456789012:role/deploy
          aws-region: us-east-1
      - id: deploy
        run: |
          pip install -r requirements.txt -t build/
          cp -r src/* build/ && cd build && zip -r ../function.zip .
          aws lambda update-function-code --function-name orders-handler --zip-file fileb://../function.zip
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/aws-lambda/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, takes a short credential, and deploys exactly that digest.
name: deploy function to lambda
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
      - id: aws
        uses: aws-actions/configure-aws-credentials@dc15517bef6b1d2dbba9c6871a971c61ecfbc08e
        with:
          role-to-assume: arn:aws:iam::123456789012:role/deploy-orders-production
          role-duration-seconds: "900"
          aws-region: us-east-1
      - id: trust
        name: refuse to deploy if the role's live trust policy was loosened
        uses: aflock-ai/cdlock@072e0d96d287321b094b184eea0c2c5ad370e98f # v0.1.2
        with:
          mode: trust
          role-arn: arn:aws:iam::123456789012:role/deploy-orders-production
          environment: production
      - id: deploy
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
        run: aws lambda update-function-code --function-name orders-handler --image-uri "123456789012.dkr.ecr.us-east-1.amazonaws.com/orders@$DIGEST"
```

## Walkthrough transcript

AWS Lambda. This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks seven lines, each where the problem is: actions pinned by tag, a deploy job that builds code, and a build cache inside the deploy.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies the image the build signed against the production policy. It passes. An image nobody built through cilock is refused. Then it checks the deploy role. Trusting only production, it passes; loosened to any branch, it is refused.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/aws-lambda
