---
title: "cdlock example: Heroku"
url: "https://cdlock.dev/#examples"
---

# Deploying to Heroku

Today's workflow: The akhileshns/heroku-deploy README (Heroku publishes no deploy action): the account API key in a repository secret, CLI piped from curl, Heroku builds the pushed source.

`cdlock check -profile github` gives it 8 refusals:

- line 1, `permissions-missing`: set top-level permissions; the legacy default token can write to the repository
- line 8, `deploy-no-environment`: job build deploys (akhileshns/heroku-deploy@v3.15.15) but declares no environment:, so no required reviewer gates it, a cloud's OIDC trust cannot pin an environment, and any secret it reads is a repository secret any branch can read; give it environment: with required reviewers
- line 11, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 11, `deploy-checkout`: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
- line 11, `uses-unpinned`: actions/checkout@v2 is not pinned to a full commit SHA; tags and branches move
- line 12, `deploy-build`: a deploy job builds or installs nothing while it holds the credential; build in another job and hand over the artifact
- line 15, `secrets-reference`: secrets.HEROKU_API_KEY: read outside a deploy job (one with environment:); a workflow pushed to any branch can read a repository secret, so store it as an environment secret behind a required reviewer and read it only there, or replace it with OIDC
- line 15, `uses-unpinned`: akhileshns/heroku-deploy@v3.15.15 is not pinned to a full commit SHA; tags and branches move

## The workflow today

```yaml
# The akhileshns/heroku-deploy README (Heroku publishes no deploy action): the account API key in a repository secret, CLI piped from curl, Heroku builds the pushed source.
name: Deploy
on:
  push:
    branches:
      - main
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v2
      - name: Install Heroku CLI
        run: |
          curl https://cli-assets.heroku.com/install.sh | sh
      - uses: akhileshns/heroku-deploy@v3.15.15
        with:
          heroku_api_key: ${{secrets.HEROKU_API_KEY}}
          heroku_app_name: "YOUR APP's NAME"
          heroku_email: "YOUR EMAIL"
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/heroku/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, copies exactly those bytes to Heroku's registry and
# releases that image through the Platform API.
# Heroku has no OIDC federation, so the credential is an environment secret:
# an OAuth authorization scoped to this app (heroku authorizations:create),
# readable only by this job, behind the environment's required reviewer.
# The build publishes one Docker v2 schema 2 manifest (not an index), the
# form Heroku's registry accepts; --preserve-digests refuses any copy that
# would change it.
name: Deploy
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
        name: copy the verified digest to Heroku and release its image id
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
          GHCR_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          HEROKU_API_KEY: ${{ secrets.HEROKU_API_KEY }}
        run: |
          skopeo copy --preserve-digests \
            --src-creds "$GITHUB_ACTOR:$GHCR_TOKEN" --dest-creds "_:$HEROKU_API_KEY" \
            "docker://ghcr.io/example/app@$DIGEST" "docker://registry.heroku.com/example-app/web:latest"
          image_id=$(skopeo inspect --raw --creds "_:$HEROKU_API_KEY" \
            "docker://registry.heroku.com/example-app/web@$DIGEST" | jq -er .config.digest)
          curl --fail-with-body -sS -X PATCH https://api.heroku.com/apps/example-app/formation \
            -H "Authorization: Bearer $HEROKU_API_KEY" \
            -H "Accept: application/vnd.heroku+json; version=3.docker-releases" \
            -H "Content-Type: application/json" \
            -d "{\"updates\":[{\"type\":\"web\",\"docker_image\":\"$image_id\"}]}"
```

## Walkthrough transcript

Heroku. This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks eight lines, each where the problem is: actions pinned by tag, a secret readable outside the deploy job, and a deploy job that builds code.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies the image the build signed against the production policy. It passes. An image nobody built through cilock is refused.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/heroku
