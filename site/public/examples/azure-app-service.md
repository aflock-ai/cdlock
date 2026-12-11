---
title: "cdlock example: Azure App Service"
url: "https://cdlock.dev/#examples"
---

# Deploying to Azure App Service

Today's workflow: GitHub's App Service container starter workflow (actions/starter-workflows deployments/azure-container-webapp.yml): a publish profile in a secret, deploy action by tag.

`cdlock check -profile github` gives it 5 refusals:

- line 15, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 15, `uses-unpinned`: actions/checkout@v4 is not pinned to a full commit SHA; tags and branches move
- line 18, `event-expression`: github.actor can carry attacker-controlled text
- line 33, `permissions-broad`: permission contents:none is broader than this job
- line 43, `uses-unpinned`: azure/webapps-deploy@v2 is not pinned to a full commit SHA; tags and branches move

## The workflow today

```yaml
# GitHub's App Service container starter workflow (actions/starter-workflows deployments/azure-container-webapp.yml): a publish profile in a secret, deploy action by tag.
name: Build and deploy a container to an Azure Web App
env:
  AZURE_WEBAPP_NAME: your-app-name
on:
  push:
    branches: [main]
  workflow_dispatch:
permissions:
  contents: read
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Set up Docker Buildx
        uses: docker/setup-buildx-action@f95db51fddba0c2d1ec667646a06c2ce06100226 # v3.0.0
      - name: Log in to GitHub container registry
        uses: docker/login-action@343f7c4344506bcbf9b4de18042ae17996df046d # v3.0.0
        with:
          registry: ghcr.io
          username: ${{ github.actor }}
          password: ${{ github.token }}
      - name: Lowercase the repo name and username
        run: echo "REPO=${GITHUB_REPOSITORY,,}" >>${GITHUB_ENV}
      - name: Build and push container image to registry
        uses: docker/build-push-action@0565240e2d4ab88bba5387d719585280857ece09 # v5.0.0
        with:
          push: true
          tags: ghcr.io/${{ env.REPO }}:${{ github.sha }}
          file: ./Dockerfile
  deploy:
    permissions:
      contents: none
    runs-on: ubuntu-latest
    needs: build
    environment:
      name: Development
      url: ${{ steps.deploy-to-webapp.outputs.webapp-url }}
    steps:
      - name: Lowercase the repo name and username
        run: echo "REPO=${GITHUB_REPOSITORY,,}" >>${GITHUB_ENV}
      - name: Deploy to Azure Web App
        id: deploy-to-webapp
        uses: azure/webapps-deploy@v2
        with:
          app-name: ${{ env.AZURE_WEBAPP_NAME }}
          publish-profile: ${{ secrets.AZURE_WEBAPP_PUBLISH_PROFILE }}
          images: ghcr.io/${{ env.REPO }}:${{ github.sha }}
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/azure-app-service/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, takes a short credential, and deploys exactly that digest.
# The publish profile is gone: azure/login exchanges the job's OIDC token for
# an Entra ID token, and the app pulls from ACR with its managed identity.
name: Build and deploy a container to an Azure Web App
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
        uses: aflock-ai/cdlock@46e9e3a22268f57462fb6f96e11d54f2a8cfab9e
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
        run: az webapp config container set --name your-app-name --resource-group rg-prod --container-image-name "exampleprod.azurecr.io/app@$DIGEST"
```

## Walkthrough transcript

Azure App Service. This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks five lines, each where the problem is: actions pinned by tag, token permissions broader than the job needs, and event expression.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies the image the build signed against the production policy. It passes. An image nobody built through cilock is refused.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/azure-app-service
