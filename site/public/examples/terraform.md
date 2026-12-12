---
title: "cdlock example: Terraform"
url: "https://cdlock.dev/#examples"
---

# Deploying to Terraform

Today's workflow: Static keys in job env reach every step, including third-party actions.

`cdlock check -profile github` gives it 9 refusals:

- line 13, `deploy-concurrency-cancel`: cancelling a deploy mid-flight leaves the target half-applied; use cancel-in-progress: false
- line 17, `static-cloud-key`: env AWS_ACCESS_KEY_ID passes a long-lived cloud key; use OIDC so a stolen value expires in minutes
- line 18, `static-cloud-key`: env AWS_SECRET_ACCESS_KEY passes a long-lived cloud key; use OIDC so a stolen value expires in minutes
- line 20, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 20, `deploy-checkout`: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
- line 20, `uses-unpinned`: actions/checkout@v4 is not pinned to a full commit SHA; tags and branches move
- line 22, `terraform-version-unpinned`: hashicorp/setup-terraform needs an exact terraform_version (for example 1.9.8); an absent, latest or ranged version changes the binary between runs
- line 22, `uses-unpinned`: hashicorp/setup-terraform@v3 is not pinned to a full commit SHA; tags and branches move
- line 24, `terraform-lockfile`: terraform init in a deploy job needs -lockfile=readonly, so it installs only the provider hashes the committed .terraform.lock.hcl names

## The workflow today

```yaml
# Static keys in job env reach every step, including third-party actions.
name: apply infrastructure with terraform
on:
  push:
    branches: [main]
    paths: [infra/**]
permissions:
  contents: read
jobs:
  apply:
    runs-on: ubuntu-latest
    environment: production
    concurrency:
      group: terraform-prod
      cancel-in-progress: true
    env:
      AWS_ACCESS_KEY_ID: ${{ secrets.AWS_ACCESS_KEY_ID }}
      AWS_SECRET_ACCESS_KEY: ${{ secrets.AWS_SECRET_ACCESS_KEY }}
    steps:
      - id: checkout
        uses: actions/checkout@v4
      - id: setup
        uses: hashicorp/setup-terraform@v3
      - id: apply
        working-directory: infra
        run: |
          terraform init
          terraform apply -auto-approve
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/terraform/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, takes a short credential, and deploys exactly that digest.
name: apply infrastructure with terraform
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
            plan.tar
      - id: digest
        run: echo "digest=$(cat out/digest)" >> "$GITHUB_OUTPUT"
      - id: upload
        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9
        with:
          name: plan
          path: plan.tar
  deploy:
    needs: [build]
    runs-on: ubuntu-latest
    environment: production
    permissions:
      contents: read
      id-token: write
    concurrency:
      group: terraform-prod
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
          name: plan
      - id: same-bytes
        name: the file deployed is the file verify proved
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
        run: echo "${DIGEST#sha256:}  plan.tar" | sha256sum -c -
      - id: setup
        uses: hashicorp/setup-terraform@dfe3c3f87815947d99a8997f908cb6525fc44e9e
        with:
          terraform_version: 1.17.3
      - id: aws
        uses: aws-actions/configure-aws-credentials@dc15517bef6b1d2dbba9c6871a971c61ecfbc08e
        with:
          role-to-assume: arn:aws:iam::123456789012:role/terraform-production
          role-duration-seconds: "900"
          aws-region: us-east-1
      - id: trust
        name: refuse to deploy if the role's live trust policy was loosened
        uses: aflock-ai/cdlock@072e0d96d287321b094b184eea0c2c5ad370e98f # v0.1.2
        with:
          mode: trust
          role-arn: arn:aws:iam::123456789012:role/terraform-production
          environment: production
      - id: apply
        run: |
          mkdir infra && tar -xf plan.tar -C infra && cd infra
          terraform init -lockfile=readonly
          terraform apply plan.tfplan
```

## Walkthrough transcript

Terraform. This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks nine lines, each where the problem is: actions pinned by tag, a long-lived cloud key, and no Terraform lock file.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies plan.tar against the production policy. It passes. Add one byte to plan.tar, and it is refused. Then it checks the deploy role. Trusting only production, it passes; loosened to any branch, it is refused.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/terraform
