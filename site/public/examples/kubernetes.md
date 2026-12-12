---
title: "cdlock example: Kubernetes"
url: "https://cdlock.dev/#examples"
---

# Deploying to Kubernetes

Today's workflow: The same deploy as most teams write it today.

`cdlock check -profile github` gives it 7 refusals:

- line 6, `permissions-broad`: permission id-token:write is broader than the whole workflow; grant write scopes on the job that needs them
- line 14, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 14, `deploy-checkout`: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
- line 14, `uses-unpinned`: actions/checkout@v4 is not pinned to a full commit SHA; tags and branches move
- line 16, `uses-unpinned`: aws-actions/configure-aws-credentials@v4 is not pinned to a full commit SHA; tags and branches move
- line 21, `uses-unpinned`: aws-actions/amazon-ecr-login@v2 is not pinned to a full commit SHA; tags and branches move
- line 23, `uses-unpinned`: docker/build-push-action@v6 is not pinned to a full commit SHA; tags and branches move

## The workflow today

```yaml
# The same deploy as most teams write it today.
name: deploy api to kubernetes
on:
  push:
    branches: [main]
permissions:
  id-token: write
  contents: read
jobs:
  deploy:
    runs-on: ubuntu-latest
    environment: production
    steps:
      - id: checkout
        uses: actions/checkout@v4
      - id: aws
        uses: aws-actions/configure-aws-credentials@v4
        with:
          role-to-assume: arn:aws:iam::123456789012:role/deploy
          aws-region: us-east-1
      - id: ecr
        uses: aws-actions/amazon-ecr-login@v2
      - id: build
        uses: docker/build-push-action@v6
        with:
          push: "true"
          tags: 123456789012.dkr.ecr.us-east-1.amazonaws.com/api:latest
      - id: apply
        run: |
          aws eks update-kubeconfig --name prod
          kubectl apply -k deploy/overlays/prod
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/kubernetes/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, takes a short credential, and deploys exactly that digest.
name: deploy api to kubernetes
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
          role-to-assume: arn:aws:iam::123456789012:role/deploy-api-production
          role-duration-seconds: "900"
          aws-region: us-east-1
      - id: trust
        name: refuse to deploy if the role's live trust policy was loosened
        uses: aflock-ai/cdlock@072e0d96d287321b094b184eea0c2c5ad370e98f # v0.1.2
        with:
          mode: trust
          role-arn: arn:aws:iam::123456789012:role/deploy-api-production
          environment: production
      - id: apply
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
        run: |
          aws eks update-kubeconfig --name prod
          kubectl set image deployment/api api="123456789012.dkr.ecr.us-east-1.amazonaws.com/api@$DIGEST"
          kubectl rollout status deployment/api --timeout=5m
```

## Walkthrough transcript

Kubernetes. This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks seven lines, each where the problem is: actions pinned by tag, a deploy job that checks out the repository, and a checkout that leaves the token on disk.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies the image the build signed against the production policy. It passes. An image nobody built through cilock is refused.

In the cluster, cdlock's admission webhook checks the same evidence. The signed image is admitted. An unsigned image is denied, and so is a tag.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/kubernetes
