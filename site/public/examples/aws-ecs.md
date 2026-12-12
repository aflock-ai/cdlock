---
title: "cdlock example: Amazon ECS"
url: "https://cdlock.dev/#examples"
---

# Deploying to Amazon ECS

Today's workflow: The AWS-documented ECS pipeline: long-lived keys in secrets, actions by tag.

`cdlock check -profile github` gives it 11 refusals:

- line 1, `permissions-missing`: set top-level permissions; the legacy default token can write to the repository
- line 11, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 11, `deploy-checkout`: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
- line 11, `uses-unpinned`: actions/checkout@v4 is not pinned to a full commit SHA; tags and branches move
- line 13, `static-cloud-key`: with.aws-access-key-id passes a long-lived cloud key; use OIDC so a stolen value expires in minutes
- line 13, `static-cloud-key`: with.aws-secret-access-key passes a long-lived cloud key; use OIDC so a stolen value expires in minutes
- line 13, `uses-unpinned`: aws-actions/configure-aws-credentials@v4 is not pinned to a full commit SHA; tags and branches move
- line 19, `uses-unpinned`: aws-actions/amazon-ecr-login@v2 is not pinned to a full commit SHA; tags and branches move
- line 21, `deploy-build`: a deploy job builds or installs nothing while it holds the credential; build in another job and hand over the artifact
- line 27, `uses-unpinned`: aws-actions/amazon-ecs-render-task-definition@v1 is not pinned to a full commit SHA; tags and branches move
- line 33, `uses-unpinned`: aws-actions/amazon-ecs-deploy-task-definition@v2 is not pinned to a full commit SHA; tags and branches move

## The workflow today

```yaml
# The AWS-documented ECS pipeline: long-lived keys in secrets, actions by tag.
name: deploy api to ecs
on:
  push:
    branches: [main]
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
          aws-access-key-id: ${{ secrets.AWS_ACCESS_KEY_ID }}
          aws-secret-access-key: ${{ secrets.AWS_SECRET_ACCESS_KEY }}
          aws-region: us-east-1
      - id: login
        uses: aws-actions/amazon-ecr-login@v2
      - id: build
        env:
          REGISTRY: ${{ steps.login.outputs.registry }}
        run: |
          docker build -t "$REGISTRY/api:$GITHUB_SHA" .
          docker push "$REGISTRY/api:$GITHUB_SHA"
      - id: render
        uses: aws-actions/amazon-ecs-render-task-definition@v1
        with:
          task-definition: task-definition.json
          container-name: api
          image: 123456789012.dkr.ecr.us-east-1.amazonaws.com/api:latest
      - id: deploy
        uses: aws-actions/amazon-ecs-deploy-task-definition@v2
        with:
          task-definition: ${{ steps.render.outputs.task-definition }}
          service: api
          cluster: prod-cluster
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/aws-ecs/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, takes a short credential, and deploys exactly that digest.
name: deploy api to ecs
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
      - id: deploy
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
        run: |
          aws ecs describe-task-definition --task-definition api --query taskDefinition > current.json
          jq --arg img "123456789012.dkr.ecr.us-east-1.amazonaws.com/api@$DIGEST" '.containerDefinitions[0].image = $img
            | {family, containerDefinitions, executionRoleArn, taskRoleArn, networkMode, requiresCompatibilities, cpu, memory}' current.json > next.json
          arn=$(aws ecs register-task-definition --cli-input-json file://next.json --query taskDefinition.taskDefinitionArn --output text)
          aws ecs update-service --cluster prod-cluster --service api --task-definition "$arn"
```

## Walkthrough transcript

Amazon ECS. This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks ten lines, each where the problem is: actions pinned by tag, a long-lived cloud key, and a deploy job that builds code.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies the image the build signed against the production policy. It passes. An image nobody built through cilock is refused. Then it checks the deploy role. Trusting only production, it passes; loosened to any branch, it is refused.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/aws-ecs
