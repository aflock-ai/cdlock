---
title: "cdlock example: Helm"
url: "https://cdlock.dev/#examples"
---

# Deploying to Helm

Today's workflow: Helm with values set at deploy time: the rendered release never existed as

`cdlock check -profile github` gives it 6 refusals:

- line 17, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 17, `deploy-checkout`: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
- line 17, `uses-unpinned`: actions/checkout@v4 is not pinned to a full commit SHA; tags and branches move
- line 19, `uses-unpinned`: azure/setup-helm@v4 is not pinned to a full commit SHA; tags and branches move
- line 21, `uses-unpinned`: azure/k8s-set-context@v4 is not pinned to a full commit SHA; tags and branches move
- line 26, `run-interpolation`: ${{ }} in run: is expanded before the shell parses it; pass the value through env: and read "$NAME"

## The workflow today

```yaml
# Helm with values set at deploy time: the rendered release never existed as
# an artifact anyone reviewed or signed.
name: deploy web with helm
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
      contents: read
      id-token: write
    steps:
      - id: checkout
        uses: actions/checkout@v4
      - id: helm
        uses: azure/setup-helm@v4
      - id: kube
        uses: azure/k8s-set-context@v4
        with:
          method: kubeconfig
          kubeconfig: ${{ secrets.KUBECONFIG }}
      - id: upgrade
        run: |
          helm upgrade --install web charts/web \
            --set image.tag=${{ github.sha }} -f charts/web/values-prod.yaml
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/helm/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, takes a short credential, and deploys exactly that digest.
name: deploy web with helm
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
          role-to-assume: arn:aws:iam::123456789012:role/deploy-web-production
          role-duration-seconds: "900"
          aws-region: us-east-1
      - id: trust
        name: refuse to deploy if the role's live trust policy was loosened
        uses: aflock-ai/cdlock@072e0d96d287321b094b184eea0c2c5ad370e98f # v0.1.2
        with:
          mode: trust
          role-arn: arn:aws:iam::123456789012:role/deploy-web-production
          environment: production
      - id: upgrade
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
        run: |
          aws eks update-kubeconfig --name prod
          helm upgrade --install web oci://123456789012.dkr.ecr.us-east-1.amazonaws.com/charts/web --version 1.4.0 \
            --set image.digest="$DIGEST" --atomic --wait
```

## Walkthrough transcript

Helm. This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks six lines, each where the problem is: actions pinned by tag, workflow input pasted into a shell command, and a deploy job that checks out the repository.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies the image the build signed against the production policy. It passes. An image nobody built through cilock is refused.

Helm installs into a namespace cdlock's admission webhook enforces. The signed image installs. An upgrade to an unsigned image is denied.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/helm
