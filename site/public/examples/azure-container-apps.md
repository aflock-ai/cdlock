---
title: "cdlock example: Azure Container Apps"
url: "https://cdlock.dev/#examples"
---

# Deploying to Azure Container Apps

`cdlock check -profile github` gives it 5 refusals:

- line 15, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 15, `deploy-checkout`: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
- line 15, `uses-unpinned`: actions/checkout@v4 is not pinned to a full commit SHA; tags and branches move
- line 17, `uses-unpinned`: azure/login@v2 is not pinned to a full commit SHA; tags and branches move
- line 23, `uses-unpinned`: azure/container-apps-deploy-action@v2 is not pinned to a full commit SHA; tags and branches move

## The workflow today

```yaml
name: deploy app to azure container apps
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
      - id: login
        uses: azure/login@v2
        with:
          client-id: ${{ secrets.AZURE_CLIENT_ID }}
          tenant-id: ${{ secrets.AZURE_TENANT_ID }}
          subscription-id: ${{ secrets.AZURE_SUBSCRIPTION_ID }}
      - id: deploy
        uses: azure/container-apps-deploy-action@v2
        with:
          appSourcePath: .
          acrName: exampleprod
          containerAppName: app
          resourceGroup: rg-prod
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/azure-container-apps/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, takes a short credential, and deploys exactly that digest.
name: deploy app to azure container apps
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
      - id: login
        uses: azure/login@a641126d1b8aa4d1fa005f4f92df94a3a4c4c906
        with:
          client-id: ${{ vars.AZURE_CLIENT_ID }}
          tenant-id: ${{ vars.AZURE_TENANT_ID }}
          subscription-id: ${{ vars.AZURE_SUBSCRIPTION_ID }}
      - id: deploy
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
        run: az containerapp update --name app --resource-group rg-prod --image "exampleprod.azurecr.io/app@$DIGEST"
```

## Walkthrough transcript

Azure Container Apps. This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks five lines, each where the problem is: actions pinned by tag, a deploy job that checks out the repository, and a checkout that leaves the token on disk.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies the image the build signed against the production policy. It passes. An image nobody built through cilock is refused.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/azure-container-apps
